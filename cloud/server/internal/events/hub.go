package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgChannel = "nex_drama_events"

type Event struct {
	ProjectID string         `json:"projectId"`
	Type      string         `json:"type"` // task.updated | review.updated | asset.updated | clip.updated | render.updated | project.updated
	EntityID  string         `json:"entityId,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
	At        time.Time      `json:"at"`
}

// Hub fans out real-time project updates across drama-api and drama-worker via PostgreSQL LISTEN/NOTIFY.
type Hub struct {
	pool *pgxpool.Pool
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func NewHub(pool *pgxpool.Pool) *Hub {
	return &Hub{
		pool: pool,
		subs: map[string]map[chan Event]struct{}{},
	}
}

// Publish persists a PG NOTIFY message so all API instances push the event to connected SSE clients.
func (h *Hub) Publish(ctx context.Context, projectID uuid.UUID, eventType, entityID string, payload map[string]any) {
	ev := Event{
		ProjectID: projectID.String(),
		Type:      eventType,
		EntityID:  entityID,
		Payload:   payload,
		At:        time.Now().UTC(),
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	if h.pool != nil {
		_, err = h.pool.Exec(ctx, "SELECT pg_notify($1, $2)", pgChannel, string(raw))
		if err != nil {
			slog.Warn("pg_notify failed, falling back to local broadcast", "err", err)
			h.broadcast(ev)
		}
		return
	}
	h.broadcast(ev)
}

func (h *Hub) Subscribe(projectID string) (<-chan Event, func()) {
	ch := make(chan Event, 32)
	h.mu.Lock()
	if h.subs[projectID] == nil {
		h.subs[projectID] = map[chan Event]struct{}{}
	}
	h.subs[projectID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[projectID], ch)
		if len(h.subs[projectID]) == 0 {
			delete(h.subs, projectID)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) broadcast(ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, key := range []string{ev.ProjectID, "*"} {
		for ch := range h.subs[key] {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// RunListener listens on PostgreSQL NOTIFY channel with automatic reconnect until ctx cancels.
func (h *Hub) RunListener(ctx context.Context) {
	if h.pool == nil {
		return
	}
	for {
		if err := h.listenOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("pg event listener reconnecting", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		} else if ctx.Err() != nil {
			return
		}
	}
}

func (h *Hub) listenOnce(ctx context.Context) error {
	conn, err := h.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN "+pgChannel); err != nil {
		return err
	}
	for {
		notif, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var ev Event
		if err := json.Unmarshal([]byte(notif.Payload), &ev); err == nil {
			h.broadcast(ev)
		}
	}
}
