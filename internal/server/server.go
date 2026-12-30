package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
	"github.com/jaimingodhani/agent-board/internal/store"
	"github.com/jaimingodhani/agent-board/internal/ui"
)

type sseEvent struct {
	name string
	data []byte
}

type broker struct {
	mu      sync.Mutex
	clients map[chan sseEvent]struct{}
}

func newBroker() *broker {
	return &broker{clients: make(map[chan sseEvent]struct{})}
}

func (b *broker) subscribe() chan sseEvent {
	ch := make(chan sseEvent, 32)
	b.mu.Lock()
	b.clients[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *broker) unsubscribe(ch chan sseEvent) {
	b.mu.Lock()
	if _, ok := b.clients[ch]; ok {
		delete(b.clients, ch)
		close(ch)
	}
	b.mu.Unlock()
}

func (b *broker) publish(name string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	ev := sseEvent{name: name, data: data}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.clients {
		select {
		case ch <- ev:
		default:
			// Slow client; drop oldest message rather than blocking producers.
		}
	}
}

// Config configures the HTTP/SSE Board server.
type Config struct {
	Store *store.SQLiteStore
	Clock board.Clock
}

// Server serves the loopback HTTP/SSE API and embedded static UI.
type Server struct {
	store  *store.SQLiteStore
	clock  board.Clock
	broker *broker
	mux    *http.ServeMux
}

// New constructs a Server with the given dependencies.
func New(cfg Config) *Server {
	clk := cfg.Clock
	if clk == nil {
		clk = board.RealClock{}
	}
	s := &Server{
		store:  cfg.Store,
		clock:  clk,
		broker: newBroker(),
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /api/signals", s.handleSignal)
	s.mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.Handle("/", ui.Handler())
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleSignal(w http.ResponseWriter, r *http.Request) {
	var sig board.Signal
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&sig); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid signal JSON"})
		return
	}
	sig.Harness = board.Harness(strings.ToLower(strings.TrimSpace(string(sig.Harness))))
	sig.ExternalSessionID = strings.TrimSpace(sig.ExternalSessionID)
	if sig.Harness == "" || sig.ExternalSessionID == "" || sig.Type == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "harness, session_id, and type are required"})
		return
	}

	now := s.clock.Now()
	if sig.Timestamp != nil && !sig.Timestamp.IsZero() {
		now = sig.Timestamp.UTC()
	}

	if sig.Type == board.SignalSubagentStarted || sig.Type == board.SignalSubagentFinished {
		parentExtID := strings.TrimSpace(sig.ParentSessionID)
		if parentExtID == "" {
			parentExtID = sig.ExternalSessionID
		}
		parentID := board.SessionID(sig.Harness, parentExtID)
		parent, err := s.store.GetSession(parentID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if parent == nil {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"ignored": true, "reason": "parent session not found"})
			return
		}
		subID := strings.TrimSpace(sig.SubagentID)
		if subID == "" {
			subID = "subagent"
		}
		sa := board.Subagent{
			SessionID:  parentID,
			SubagentID: subID,
			Role:       strings.TrimSpace(sig.SubagentRole),
			StartedAt:  now,
		}
		if sig.Type == board.SignalSubagentStarted {
			sa.Status = "running"
		} else {
			sa.Status = "finished"
			finished := now
			sa.FinishedAt = &finished
		}
		if err := s.store.UpsertSubagent(sa); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		parent.LastSignalAt = now
		updated, err := s.store.UpsertSession(*parent)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.broker.publish("session_upserted", updated)
		writeJSON(w, http.StatusOK, updated)
		return
	}

	id := board.SessionID(sig.Harness, sig.ExternalSessionID)
	cur, err := s.store.GetSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	next := board.ApplySignal(cur, sig, now)
	saved, err := s.store.UpsertSession(next)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.broker.publish("session_upserted", saved)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": sessions,
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := s.broker.subscribe()
	defer s.broker.unsubscribe(ch)

	_, _ = fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
