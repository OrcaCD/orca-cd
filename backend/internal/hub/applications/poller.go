package applications

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const pollerCheckInterval = 30 * time.Second

const repositorySyncInProgressMessage = "repository sync already in progress"

var DefaultPoller *Poller

type PollerStats struct {
	IntervalSeconds     int64
	ActiveSyncs         int
	LastTickAt          *time.Time
	RejectedManualSyncs int64
}

type Poller struct {
	log                 *zerolog.Logger
	done                chan struct{}
	syncing             sync.Map // repo ID → struct{}, prevents concurrent syncs for the same repo
	ctx                 context.Context
	cancel              context.CancelFunc
	wg                  sync.WaitGroup // tracks in-flight TriggerSync goroutines
	stopOnce            sync.Once
	lastTick            atomic.Int64
	rejectedManualSyncs atomic.Int64
}

func NewPoller(log *zerolog.Logger) *Poller {
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec
	return &Poller{
		log:    log,
		done:   make(chan struct{}),
		ctx:    ctx,
		cancel: cancel,
	}
}

func (p *Poller) Start() {
	p.wg.Go(p.run)
}

// Stop cancels in-flight syncs and waits for them to finish.
func (p *Poller) Stop() {
	p.stopOnce.Do(func() {
		p.cancel()
		close(p.done)
		p.wg.Wait()
	})
}

func (p *Poller) run() {
	ticker := time.NewTicker(pollerCheckInterval)
	defer ticker.Stop()
	p.pollRepositories()
	for {
		select {
		case <-ticker.C:
			p.pollRepositories()
		case <-p.done:
			return
		}
	}
}

func (p *Poller) Stats() PollerStats {
	stats := PollerStats{
		IntervalSeconds: int64(pollerCheckInterval / time.Second),
	}
	if p == nil {
		return stats
	}
	p.syncing.Range(func(_, _ any) bool {
		stats.ActiveSyncs++
		return true
	})
	if nanos := p.lastTick.Load(); nanos > 0 {
		t := time.Unix(0, nanos).UTC()
		stats.LastTickAt = &t
	}
	stats.RejectedManualSyncs = p.rejectedManualSyncs.Load()
	return stats
}

func (p *Poller) pollRepositories() {
	if db.DB == nil {
		return
	}
	p.lastTick.Store(time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	repos, err := gorm.G[models.Repository](db.DB).
		Where("sync_type = ?", models.SyncTypePolling).
		Find(ctx)
	if err != nil {
		p.log.Error().Err(err).Msg("poller: failed to list polling repositories")
		return
	}
	now := time.Now()
	for i := range repos {
		if isDue(&repos[i], now) {
			p.TriggerSync(&repos[i], SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling})
		}
	}
}

// TriggerSync initiates an async sync for the given repository and reports whether
// it was accepted. Duplicate scheduled polls remain silent; rejected manual syncs
// are recorded in each affected application's history.
func (p *Poller) TriggerSync(repo *models.Repository, origin SyncOrigin) bool {
	if db.DB == nil {
		return false
	}
	if _, loaded := p.syncing.LoadOrStore(repo.Id, struct{}{}); loaded {
		if origin.Source == models.ApplicationEventSourceManual {
			p.rejectedManualSyncs.Add(1)
			p.recordManualSyncConflict(repo, origin)
		}
		return false
	}
	repoCopy := *repo
	p.wg.Go(func() {
		defer p.syncing.Delete(repoCopy.Id)
		ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
		defer cancel()
		SyncRepository(ctx, &repoCopy, origin, p.log)
	})
	return true
}

// TryLockRepositorySync attempts to claim the in-flight sync slot for repoID,
// coordinating with TriggerSync so any trigger source (scheduled poll, manual
// sync, or a webhook/GitHub Actions handler calling this directly) cannot run
// a sync for the same repository concurrently. Callers must invoke the
// returned release func once their own sync attempt returns.
func (p *Poller) TryLockRepositorySync(repoID string) (release func(), ok bool) {
	if _, loaded := p.syncing.LoadOrStore(repoID, struct{}{}); loaded {
		return nil, false
	}
	return func() { p.syncing.Delete(repoID) }, true
}

func (p *Poller) recordManualSyncConflict(repo *models.Repository, origin SyncOrigin) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	apps, err := GetAllApplicationsForRepo(ctx, repo)
	if err != nil {
		p.log.Error().Err(err).Str("repositoryId", repo.Id).
			Msg("failed to load applications for rejected manual sync")
		return
	}
	for i := range apps {
		recordSyncFailure(ctx, &apps[i], origin, "", "", repositorySyncInProgressMessage, p.log)
	}
}

// isDue reports whether a polling repository should be synced right now.
func isDue(repo *models.Repository, now time.Time) bool {
	if repo.PollingInterval == nil {
		return false
	}
	interval := *repo.PollingInterval
	if repo.LastSyncedAt == nil {
		return true
	}
	return now.Sub(*repo.LastSyncedAt) >= interval
}
