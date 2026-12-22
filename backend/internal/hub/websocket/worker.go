package websocket

import (
	"context"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
)

type Worker struct {
	hub      *Hub
	log      *zerolog.Logger
	mu       sync.Mutex
	started  bool
	stopped  bool
	done     chan struct{}
	wg       sync.WaitGroup
	stopOnce sync.Once
}

func NewWorker(h *Hub, log *zerolog.Logger) *Worker {
	return &Worker{
		hub:  h,
		log:  log,
		done: make(chan struct{}),
	}
}

// Start begins a background ticker that broadcasts a message every 60 seconds.
func (w *Worker) Start() {
	w.mu.Lock()
	if w.started || w.stopped {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.wg.Go(func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case t := <-ticker.C:
				w.expireAgentUpdates(t)
				w.log.Debug().Msgf("Worker broadcasting ping: %s", t)
				w.hub.Broadcast(&messages.ServerMessage{
					Payload: &messages.ServerMessage_Ping{
						Ping: &messages.PingRequest{
							Timestamp: time.Now().UnixMilli(),
						},
					},
				})
			case <-w.done:
				return
			}
		}
	})
	w.mu.Unlock()
}

func (w *Worker) expireAgentUpdates(now time.Time) {
	if db.DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentIDs, err := ExpireAgentUpdates(ctx, now)
	if err != nil {
		w.log.Error().Err(err).Msg("failed to expire stuck agent updates")
	}
	topics := make([]sse.Topic, 0, len(agentIDs))
	for _, agentID := range agentIDs {
		w.log.Warn().Str("agent_id", agentID).Msg("agent update did not finish in time")
		topics = append(topics, sse.TopicAgents.For(agentID))
	}
	sse.PublishUpdate(topics...)
}

// Stop halts the background ticker and waits for the worker goroutine to exit.
func (w *Worker) Stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		w.mu.Lock()
		w.stopped = true
		close(w.done)
		w.mu.Unlock()
	})
	w.wg.Wait()
}
