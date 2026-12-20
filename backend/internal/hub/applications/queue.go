package applications

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/rs/zerolog"
)

var Log = logger.New("hub")

const defaultWorkerCount = 4
const maxQueueSize = defaultWorkerCount * 6
const jobTimeout = 3 * time.Minute

// Concurrent syncs for the same application are guarded at two levels: every
// sync entry point (poller, manual trigger, webhooks, GitHub Actions) claims
// the target repository's slot via Poller.TryLockRepositorySync before
// enqueuing jobs, and the agent serializes Deploy/Remove calls per
// application, so overlapping triggers cannot run docker compose concurrently
// against the same project.

type QueueStats struct {
	Queued            int
	Capacity          int
	Workers           int
	ActiveWorkers     int
	Processed         int64
	Dropped           int64
	JobTimeoutSeconds int64
}

type Queue struct {
	jobs      chan syncJob
	log       *zerolog.Logger
	workers   int
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.RWMutex
	started   bool
	stopped   bool
	wg        sync.WaitGroup
	stopOnce  sync.Once
	active    atomic.Int64
	processed atomic.Int64
	dropped   atomic.Int64
}

var DefaultQueue *Queue

func NewQueue(log *zerolog.Logger) *Queue {
	ctx, cancel := context.WithCancel(context.Background())
	return &Queue{
		jobs:    make(chan syncJob, maxQueueSize),
		log:     log,
		workers: defaultWorkerCount,
		ctx:     ctx,
		cancel:  cancel,
	}
}

func (q *Queue) Start() {
	q.mu.Lock()
	if q.started || q.stopped {
		q.mu.Unlock()
		return
	}
	q.started = true
	for range q.workers {
		q.wg.Go(func() {
			for job := range q.jobs {
				if q.ctx.Err() != nil {
					return
				}
				q.active.Add(1)
				ctx, cancel := context.WithTimeout(q.ctx, jobTimeout)
				processSyncJob(ctx, job, q.log)
				cancel()
				q.active.Add(-1)
				q.processed.Add(1)
			}
		})
	}
	q.mu.Unlock()
}

// Stop stops accepting new jobs, cancels in-flight jobs, and waits for all
// worker goroutines to exit.
func (q *Queue) Stop() {
	if q == nil {
		return
	}
	q.stopOnce.Do(func() {
		q.mu.Lock()
		q.stopped = true
		q.cancel()
		close(q.jobs)
		q.mu.Unlock()
	})
	q.wg.Wait()
}

func (q *Queue) Stats() QueueStats {
	if q == nil {
		return QueueStats{
			Capacity:          maxQueueSize,
			Workers:           defaultWorkerCount,
			JobTimeoutSeconds: int64(jobTimeout / time.Second),
		}
	}
	return QueueStats{
		Queued:            len(q.jobs),
		Capacity:          cap(q.jobs),
		Workers:           q.workers,
		ActiveWorkers:     int(q.active.Load()),
		Processed:         q.processed.Load(),
		Dropped:           q.dropped.Load(),
		JobTimeoutSeconds: int64(jobTimeout / time.Second),
	}
}

func (q *Queue) Enqueue(repo *models.Repository, provider repositories.Provider, apps []models.Application, commit, commitMessage string, origin SyncOrigin) {
	var enqueuedAny bool
	for _, app := range apps {
		job := syncJob{
			Application:        app,
			Repository:         *repo,
			RepositoryProvider: provider,
			Commit:             commit,
			CommitMessage:      commitMessage,
			Origin:             origin,
		}

		var dropped, stopped bool
		q.mu.RLock()
		if q.stopped {
			stopped = true
		} else {
			select {
			case q.jobs <- job:
				enqueuedAny = true
			default:
				dropped = true
			}
		}
		q.mu.RUnlock()

		if stopped {
			return
		}
		if dropped {
			enqueuedAny = true
			q.dropped.Add(1)
			q.log.Warn().Str("applicationId", app.Id).Msg("sync queue full, dropping job")
			recordSyncFailure(context.Background(), &app, origin, commit, commitMessage, "sync queue full, job dropped", q.log)
		}
	}

	if enqueuedAny {
		sse.PublishUpdate(sse.TopicApplications)
	}
}
