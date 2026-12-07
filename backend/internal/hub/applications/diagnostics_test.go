package applications

import (
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/rs/zerolog"
)

func TestQueueStats_NilAndDroppedJobs(t *testing.T) {
	var nilQueue *Queue
	nilStats := nilQueue.Stats()
	if nilStats.Capacity != maxQueueSize || nilStats.Workers != defaultWorkerCount {
		t.Fatalf("unexpected nil queue stats: %+v", nilStats)
	}

	nop := zerolog.Nop()
	q := &Queue{
		jobs:    make(chan syncJob, 1),
		log:     &nop,
		workers: 2,
	}

	setupTestDB(t)

	repo := &models.Repository{Id: "repo-1"}
	apps := []models.Application{
		{Id: "app-1"},
		{Id: "app-2"},
	}
	q.Enqueue(repo, nil, apps, "abc1234", "msg", SyncOrigin{Source: models.ApplicationEventSourceManual})

	stats := q.Stats()
	if stats.Queued != 1 {
		t.Errorf("expected Queued=1, got %d", stats.Queued)
	}
	if stats.Capacity != 1 {
		t.Errorf("expected Capacity=1, got %d", stats.Capacity)
	}
	if stats.Dropped != 1 {
		t.Errorf("expected Dropped=1, got %d", stats.Dropped)
	}
	if stats.Workers != 2 {
		t.Errorf("expected Workers=2, got %d", stats.Workers)
	}
}

func TestPollerStats_NilAndActiveSyncLocks(t *testing.T) {
	var nilPoller *Poller
	if got := nilPoller.Stats(); got.IntervalSeconds != int64(pollerCheckInterval/time.Second) || got.ActiveSyncs != 0 {
		t.Fatalf("unexpected nil poller stats: %+v", got)
	}

	nop := zerolog.Nop()
	p := NewPoller(&nop)
	t.Cleanup(p.Stop)

	release, ok := p.TryLockRepositorySync("repo-1")
	if !ok {
		t.Fatal("expected TryLockRepositorySync to succeed")
	}
	defer release()

	stats := p.Stats()
	if stats.ActiveSyncs != 1 {
		t.Errorf("expected ActiveSyncs=1, got %d", stats.ActiveSyncs)
	}
	if stats.LastTickAt != nil {
		t.Errorf("expected LastTickAt=nil before first tick, got %v", stats.LastTickAt)
	}

	p.lastTick.Store(time.Now().UnixNano())
	p.rejectedManualSyncs.Add(2)

	stats = p.Stats()
	if stats.LastTickAt == nil {
		t.Error("expected LastTickAt to be populated")
	}
	if stats.RejectedManualSyncs != 2 {
		t.Errorf("expected RejectedManualSyncs=2, got %d", stats.RejectedManualSyncs)
	}
}

func TestImagePullDebouncerStats_CoalescesBursts(t *testing.T) {
	var nilDebouncer *ImagePullDebouncer
	if got := nilDebouncer.Stats(); got.Pending != 0 || got.Coalesced != 0 {
		t.Fatalf("unexpected nil debouncer stats: %+v", got)
	}

	nop := zerolog.Nop()
	d := &ImagePullDebouncer{
		log:      &nop,
		window:   time.Hour,
		maxDelay: time.Hour,
		pending:  make(map[string]*pendingImagePull),
	}
	t.Cleanup(d.Stop)

	d.Schedule("app-1", models.ApplicationEventSourceImageWebhook, "nginx:latest")
	d.Schedule("app-1", models.ApplicationEventSourceImageWebhook, "nginx:latest")
	d.Schedule("app-1", models.ApplicationEventSourceImageWebhook, "redis:7")
	d.Schedule("app-2", models.ApplicationEventSourceImageWebhook, "postgres:16")

	stats := d.Stats()
	if stats.Pending != 2 {
		t.Errorf("expected Pending=2, got %d", stats.Pending)
	}
	if stats.Coalesced != 2 {
		t.Errorf("expected Coalesced=2, got %d", stats.Coalesced)
	}
}
