package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jaimingodhani/agent-board/internal/adapter"
	"github.com/jaimingodhani/agent-board/internal/board"
	"github.com/jaimingodhani/agent-board/internal/focus"
	"github.com/jaimingodhani/agent-board/internal/messenger"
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
	Store     *store.SQLiteStore
	Clock     board.Clock
	Focuser   board.WindowFocuser
	Messenger board.SessionMessenger
	HomeDir   string
}

// Server serves the loopback HTTP/SSE API and embedded static UI.
type Server struct {
	store     *store.SQLiteStore
	clock     board.Clock
	focuser   board.WindowFocuser
	messenger board.SessionMessenger
	homeDir   string
	broker    *broker
	mux       *http.ServeMux
}

// New constructs a Server with the given dependencies.
func New(cfg Config) *Server {
	clk := cfg.Clock
	if clk == nil {
		clk = board.RealClock{}
	}
	focuser := cfg.Focuser
	if focuser == nil {
		focuser = focus.New()
	}
	msgr := cfg.Messenger
	if msgr == nil {
		msgr = messenger.New()
	}
	home := strings.TrimSpace(cfg.HomeDir)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	s := &Server{
		store:     cfg.Store,
		clock:     clk,
		focuser:   focuser,
		messenger: msgr,
		homeDir:   home,
		broker:    newBroker(),
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("POST /api/signals", s.handleSignal)
	s.mux.HandleFunc("GET /api/sessions", s.handleListSessions)
	s.mux.HandleFunc("POST /api/sessions/clear-done", s.handleClearDone)
	s.mux.HandleFunc("GET /api/sessions/{id}/peek", s.handlePeek)
	s.mux.HandleFunc("POST /api/sessions/{id}/focus", s.handleFocus)
	s.mux.HandleFunc("POST /api/sessions/{id}/message", s.handleSendMessage)
	s.mux.HandleFunc("POST /api/sessions/{id}/ack", s.handleAck)
	s.mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDelete)
	s.mux.HandleFunc("GET /api/import/discover", s.handleDiscoverImport)
	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.Handle("/", ui.Handler())
}

// SweepStale transitions Working Sessions silent for >30m into stale Done.
func (s *Server) SweepStale() ([]board.Session, error) {
	sessions, err := s.store.ListSessions()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	var updated []board.Session
	for _, sess := range sessions {
		if sess.State == board.StateWorking && now.Sub(sess.LastSignalAt) > board.StaleAfter {
			sess.State = board.StateDone
			sess.Stale = true
			sess.ActiveTool = ""
			sess.ToolStartedAt = nil
			sess.StateChangedAt = now
			saved, err := s.store.UpsertSession(sess)
			if err != nil {
				return updated, err
			}
			s.broker.publish("session_upserted", saved)
			updated = append(updated, saved)
		}
	}
	return updated, nil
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
	if _, err := s.SweepStale(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	all, err := s.store.ListSessions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	now := s.clock.Now()
	visible := make([]board.Session, 0, len(all))
	wsSet := make(map[string]struct{})
	hSet := make(map[string]struct{})
	for _, sess := range all {
		if sess.State == board.StateDone && now.Sub(sess.StateChangedAt) > board.DoneVisibleFor {
			continue
		}
		visible = append(visible, sess)
		if sess.WorkspaceName != "" {
			wsSet[sess.WorkspaceName] = struct{}{}
		}
		if sess.Harness != "" {
			hSet[string(sess.Harness)] = struct{}{}
		}
	}
	workspaces := sortedKeys(wsSet)
	harnesses := sortedKeys(hSet)
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions":   visible,
		"workspaces": workspaces,
		"harnesses":  harnesses,
	})
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Server) handlePeek(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	subagents, err := s.store.ListSubagents(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var transcript board.PeekTranscript
	if ad, err := adapter.Lookup(string(sess.Harness)); err == nil {
		t, readErr := ad.ReadPeek(sess.TranscriptPath)
		if readErr != nil {
			transcript = board.PeekTranscript{Available: false, Note: "Unable to read transcript."}
		} else {
			transcript = t
		}
	} else {
		transcript = board.PeekTranscript{Available: false, Note: "Transcript preview is unavailable for this Harness."}
	}
	outSess := *sess
	if outSess.Workspace == "" && transcript.Workspace != "" {
		outSess.Workspace = transcript.Workspace
		outSess.WorkspaceName = board.DeriveWorkspaceName(transcript.Workspace)
	}
	if outSess.Model == "" && transcript.Model != "" {
		outSess.Model = transcript.Model
	}
	writeJSON(w, http.StatusOK, board.PeekResponse{
		Session:    outSess,
		Subagents:  subagents,
		Transcript: transcript,
	})
}

func (s *Server) handleFocus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	res := s.focuser.Focus(r.Context(), board.FocusTarget{
		Harness:           sess.Harness,
		ParentApp:         sess.ParentApp,
		ExternalSessionID: sess.ExternalSessionID,
		Workspace:         sess.Workspace,
		Title:             sess.Title,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid message JSON"})
		return
	}
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}

	onDone := func(runErr error) {
		cur, getErr := s.store.GetSession(id)
		if getErr != nil || cur == nil || cur.State != board.StateWorking {
			return
		}
		stopSig := board.Signal{
			Type:              board.SignalTurnStopped,
			Harness:           cur.Harness,
			ExternalSessionID: cur.ExternalSessionID,
			StopReason:        "NO_TOOL_CALL",
		}
		if runErr != nil {
			stopSig.StopReason = "ERROR"
			stopSig.Preview = board.TruncateRunes(runErr.Error(), board.MaxPreviewRunes)
		}
		next := board.ApplySignal(cur, stopSig, s.clock.Now())
		if saved, saveErr := s.store.UpsertSession(next); saveErr == nil {
			s.broker.publish("session_upserted", saved)
		}
	}

	res := s.messenger.Send(r.Context(), board.MessageTarget{
		Harness:           sess.Harness,
		ExternalSessionID: sess.ExternalSessionID,
		Workspace:         sess.Workspace,
		Message:           msg,
	}, onDone)

	if res.Sent && res.Mode == "resume_cli" {
		turnSig := board.Signal{
			Type:              board.SignalTurnStarted,
			Harness:           sess.Harness,
			ExternalSessionID: sess.ExternalSessionID,
			Preview:           msg,
		}
		next := board.ApplySignal(sess, turnSig, s.clock.Now())
		saved, saveErr := s.store.UpsertSession(next)
		if saveErr == nil {
			s.broker.publish("session_upserted", saved)
			res.Session = &saved
		}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAck(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cur, err := s.store.GetSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if cur == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	if cur.State == board.StateDone {
		writeJSON(w, http.StatusOK, *cur)
		return
	}
	if cur.State != board.StateNeedsReview && cur.State != board.StateNeedsInput {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "only Needs Review or Needs Input sessions can be acknowledged"})
		return
	}
	now := s.clock.Now()
	cur.State = board.StateDone
	cur.ActiveTool = ""
	cur.ToolStartedAt = nil
	cur.AcknowledgedAt = &now
	cur.StateChangedAt = now
	saved, err := s.store.UpsertSession(*cur)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.broker.publish("session_upserted", saved)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	deleted, err := s.store.DeleteSession(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !deleted {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}
	s.broker.publish("session_removed", map[string]string{"id": id})
	writeJSON(w, http.StatusOK, map[string]any{"removed": true, "id": id})
}

func (s *Server) handleClearDone(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListSessions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	now := s.clock.Now()
	ids := make([]string, 0)
	for _, sess := range all {
		if sess.State == board.StateDone && now.Sub(sess.StateChangedAt) <= board.DoneVisibleFor {
			deleted, err := s.store.DeleteSession(sess.ID)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if deleted {
				ids = append(ids, sess.ID)
			}
		}
	}
	s.broker.publish("board_cleared", map[string]any{"ids": ids})
	writeJSON(w, http.StatusOK, map[string]any{"cleared": len(ids), "ids": ids})
}

func (s *Server) handleDiscoverImport(w http.ResponseWriter, r *http.Request) {
	hours := 168
	now := s.clock.Now()
	var since time.Time
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("hours")))
	switch q {
	case "":
		since = now.Add(-time.Duration(hours) * time.Hour)
	case "0", "all":
		// Zero time means scan all available local sessions.
	default:
		if parsed, err := strconv.Atoi(q); err == nil && parsed > 0 && parsed <= 8760 {
			hours = parsed
		}
		since = now.Add(-time.Duration(hours) * time.Hour)
	}
	existing, err := s.store.ListSessions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	existingIDs := make(map[string]struct{}, len(existing))
	for _, sess := range existing {
		if sess.State == board.StateDone && now.Sub(sess.StateChangedAt) > board.DoneVisibleFor {
			continue
		}
		existingIDs[sess.ID] = struct{}{}
	}

	candidates := make([]board.DiscoveredSession, 0)
	for _, ad := range adapter.Registry() {
		found, err := ad.DiscoverRecent(s.homeDir, since)
		if err != nil {
			continue
		}
		for _, c := range found {
			if _, present := existingIDs[c.ID]; present {
				continue
			}
			candidates = append(candidates, c)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].LastActivityAt.After(candidates[j].LastActivityAt)
	})
	writeJSON(w, http.StatusOK, map[string]any{"sessions": candidates})
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sessions []board.DiscoveredSession `json:"sessions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid import JSON"})
		return
	}
	now := s.clock.Now()
	imported := make([]board.Session, 0, len(body.Sessions))
	for _, c := range body.Sessions {
		harness := board.Harness(strings.ToLower(strings.TrimSpace(string(c.Harness))))
		extID := strings.TrimSpace(c.ExternalSessionID)
		if harness == "" || extID == "" {
			continue
		}
		id := board.SessionID(harness, extID)
		if cur, err := s.store.GetSession(id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		} else if cur != nil && cur.State != board.StateDone {
			// Do not clobber an active live Session on the Board.
			continue
		}
		state := c.State
		if state != board.StateNeedsReview && state != board.StateDone {
			state = board.StateDone
		}
		lastAct := c.LastActivityAt.UTC()
		if lastAct.IsZero() {
			lastAct = now
		}
		title := board.TruncateRunes(c.Title, board.MaxTitleRunes)
		if title == "" {
			title = "Imported session"
		}
		ws := strings.TrimSpace(c.Workspace)
		sess := board.Session{
			ID:                id,
			Harness:           harness,
			ExternalSessionID: extID,
			Workspace:         ws,
			WorkspaceName:     board.DeriveWorkspaceName(ws),
			Title:             title,
			State:             state,
			Preview:           board.TruncateRunes(c.Preview, board.MaxPreviewRunes),
			TranscriptPath:    strings.TrimSpace(c.TranscriptPath),
			Model:             strings.TrimSpace(c.Model),
			StateChangedAt:    now,
			LastSignalAt:      lastAct,
			CreatedAt:         lastAct,
		}
		saved, err := s.store.UpsertSession(sess)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.broker.publish("session_upserted", saved)
		imported = append(imported, saved)
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": imported})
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
