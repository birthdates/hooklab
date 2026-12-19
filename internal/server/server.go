package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/birthdates/hooklab/internal/diff"
	"github.com/birthdates/hooklab/internal/sig"
	"github.com/birthdates/hooklab/internal/store"
	"github.com/birthdates/hooklab/internal/web"
)

// Server wires the webhook ingestion endpoint, REST API, SSE stream, and embedded UI.
type Server struct {
	store   *store.Store
	mux     *http.ServeMux
	client  *http.Client
	subMu   sync.Mutex
	subs    map[chan []byte]struct{}
	version string
}

// New constructs a ready-to-serve HookLab HTTP server.
func New(s *store.Store, version string) *Server {
	if version == "" {
		version = "dev"
	}
	srv := &Server{
		store:   s,
		mux:     http.NewServeMux(),
		client:  &http.Client{Timeout: 10 * time.Second},
		subs:    make(map[chan []byte]struct{}),
		version: version,
	}
	srv.routes()
	return srv
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	// Webhook ingestion
	s.mux.HandleFunc("/in/", s.handleIngest)

	// API
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("/api/events", s.handleSSE)
	s.mux.HandleFunc("/api/endpoints", s.handleEndpoints)
	s.mux.HandleFunc("/api/endpoints/", s.handleEndpointBySlug)
	s.mux.HandleFunc("/api/deliveries", s.handleDeliveries)
	s.mux.HandleFunc("/api/deliveries/", s.handleDeliveryByID)
	s.mux.HandleFunc("/api/rules", s.handleRules)
	s.mux.HandleFunc("/api/rules/", s.handleRuleByID)
	s.mux.HandleFunc("/api/diff", s.handleDiff)
	s.mux.HandleFunc("/api/replay", s.handleReplay)
	s.mux.HandleFunc("/api/theme", s.handleTheme)
	s.mux.HandleFunc("/api/undo", s.handleUndo)
	s.mux.HandleFunc("/api/redo", s.handleRedo)

	// Embedded UI static assets
	staticFS, err := fs.Sub(web.Assets, "static")
	if err == nil {
		s.mux.Handle("/", http.FileServer(http.FS(staticFS)))
	}
}

func (s *Server) broadcast(event string, payload any) {
	data, err := json.Marshal(map[string]any{"event": event, "data": payload})
	if err != nil {
		return
	}
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- data:
		default:
		}
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	undo, redo := s.store.UndoCounts()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"version":    s.version,
		"theme":      s.store.Theme(),
		"endpoints":  len(s.store.ListEndpoints()),
		"deliveries": len(s.store.ListDeliveries("", "")),
		"rules":      len(s.store.ListRules()),
		"undo_depth": undo,
		"redo_depth": redo,
	})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 16)
	s.subMu.Lock()
	s.subs[ch] = struct{}{}
	s.subMu.Unlock()
	defer func() {
		s.subMu.Lock()
		delete(s.subs, ch)
		s.subMu.Unlock()
		close(ch)
	}()

	fmt.Fprintf(w, "data: {\"event\":\"connected\"}\n\n")
	flusher.Flush()

	ctx := r.Context()
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	slug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/in/"), "/")
	if slug == "" {
		slug = "default"
	}
	// Limit body to 4 MiB
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	defer r.Body.Close()

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		headers[k] = strings.Join(vals, ", ")
	}
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}

	bodyStr := string(bodyBytes)
	if strings.Contains(strings.ToLower(ct), "json") && len(bodyBytes) > 0 {
		var buf bytes.Buffer
		if err := json.Indent(&buf, bodyBytes, "", "  "); err == nil {
			bodyStr = buf.String()
		}
	}

	ep, exists := s.store.GetEndpoint(slug)
	if !exists {
		ep, _ = s.store.UpsertEndpoint(store.Endpoint{
			Slug:        slug,
			Name:        slug,
			Description: "Auto-created on first webhook delivery.",
		})
	}

	sigRes := sig.Verify(headers, bodyBytes, ep.Secret, ep.SigScheme, ep.SigHeader)

	// Apply matching rules
	extraHeaders := map[string]string{}
	var forwardTargets []string
	for _, rule := range s.store.ListRules() {
		if !rule.Enabled {
			continue
		}
		if rule.EndpointSlug != "" && rule.EndpointSlug != "*" && rule.EndpointSlug != slug {
			continue
		}
		if rule.MatchHeader != "" {
			if !strings.EqualFold(headers[rule.MatchHeader], rule.MatchValue) {
				continue
			}
		}
		if rule.BodyContains != "" && !strings.Contains(bodyStr, rule.BodyContains) {
			continue
		}
		for k, v := range rule.AddHeaders {
			extraHeaders[k] = v
		}
		if rule.TargetURL != "" {
			forwardTargets = append(forwardTargets, rule.TargetURL)
		}
	}
	for k, v := range extraHeaders {
		headers[k] = v
	}

	d, err := s.store.AddDelivery(store.Delivery{
		Endpoint:    slug,
		Method:      r.Method,
		Path:        r.URL.Path,
		Query:       r.URL.RawQuery,
		Headers:     headers,
		Body:        bodyStr,
		ContentType: ct,
		SizeBytes:   len(bodyBytes),
		RemoteAddr:  r.RemoteAddr,
		Signature:   sigRes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store delivery: "+err.Error())
		return
	}

	if ep.ForwardAuto && ep.ForwardURL != "" {
		forwardTargets = append(forwardTargets, ep.ForwardURL)
	}

	for _, target := range forwardTargets {
		go s.execReplay(d.ID, r.Method, target, headers, bodyStr)
	}

	s.broadcast("delivery", d)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted":  true,
		"id":        d.ID,
		"endpoint":  d.Endpoint,
		"signature": d.Signature,
	})
}

func (s *Server) handleEndpoints(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.ListEndpoints())
	case http.MethodPost, http.MethodPut:
		var ep store.Endpoint
		if err := json.NewDecoder(r.Body).Decode(&ep); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
		saved, err := s.store.UpsertEndpoint(ep)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.broadcast("refresh", nil)
		writeJSON(w, http.StatusOK, saved)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleEndpointBySlug(w http.ResponseWriter, r *http.Request) {
	slug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/endpoints/"), "/")
	if slug == "" {
		writeError(w, http.StatusBadRequest, "endpoint slug required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		ep, ok := s.store.GetEndpoint(slug)
		if !ok {
			writeError(w, http.StatusNotFound, "endpoint not found")
			return
		}
		writeJSON(w, http.StatusOK, ep)
	case http.MethodDelete:
		if err := s.store.DeleteEndpoint(slug); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "endpoint not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broadcast("refresh", nil)
		writeJSON(w, http.StatusOK, map[string]string{"deleted": slug})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleDeliveries(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		ep := r.URL.Query().Get("endpoint")
		q := r.URL.Query().Get("q")
		writeJSON(w, http.StatusOK, s.store.ListDeliveries(ep, q))
	case http.MethodDelete:
		ep := r.URL.Query().Get("endpoint")
		if err := s.store.ClearDeliveries(ep); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broadcast("refresh", nil)
		writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleDeliveryByID(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/deliveries/"), "/")
	if strings.HasSuffix(trimmed, "/curl") {
		id := strings.TrimSuffix(trimmed, "/curl")
		d, ok := s.store.GetDelivery(id)
		if !ok {
			writeError(w, http.StatusNotFound, "delivery not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"curl": buildCurl(d)})
		return
	}
	id := trimmed
	switch r.Method {
	case http.MethodGet:
		d, ok := s.store.GetDelivery(id)
		if !ok {
			writeError(w, http.StatusNotFound, "delivery not found")
			return
		}
		writeJSON(w, http.StatusOK, d)
	case http.MethodDelete:
		if err := s.store.DeleteDelivery(id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, http.StatusNotFound, "delivery not found")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.broadcast("refresh", nil)
		writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.store.ListRules())
	case http.MethodPost, http.MethodPut:
		var rule store.Rule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
		saved, err := s.store.UpsertRule(rule)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.broadcast("refresh", nil)
		writeJSON(w, http.StatusOK, saved)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleRuleByID(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/rules/"), "/")
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.store.DeleteRule(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "rule not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcast("refresh", nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	leftID := r.URL.Query().Get("left")
	rightID := r.URL.Query().Get("right")
	left, ok1 := s.store.GetDelivery(leftID)
	right, ok2 := s.store.GetDelivery(rightID)
	if !ok1 || !ok2 {
		writeError(w, http.StatusNotFound, "both left and right delivery IDs must exist")
		return
	}
	res := diff.Lines(left.Body, right.Body)
	writeJSON(w, http.StatusOK, map[string]any{
		"left_id":  leftID,
		"right_id": rightID,
		"diff":     res,
	})
}

type replayReq struct {
	DeliveryID string            `json:"delivery_id"`
	TargetURL  string            `json:"target_url"`
	Method     string            `json:"method"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

func (s *Server) handleReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req replayReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	d, ok := s.store.GetDelivery(req.DeliveryID)
	if !ok {
		writeError(w, http.StatusNotFound, "delivery not found")
		return
	}
	if strings.TrimSpace(req.TargetURL) == "" {
		writeError(w, http.StatusBadRequest, "target_url is required")
		return
	}
	method := req.Method
	if method == "" {
		method = d.Method
	}
	headers := req.Headers
	if headers == nil {
		headers = d.Headers
	}
	body := req.Body
	if body == "" {
		body = d.Body
	}
	attempt, updated := s.execReplay(d.ID, method, req.TargetURL, headers, body)
	writeJSON(w, http.StatusOK, map[string]any{
		"attempt":  attempt,
		"delivery": updated,
	})
}

func (s *Server) execReplay(deliveryID, method, targetURL string, headers map[string]string, body string) (store.ReplayAttempt, store.Delivery) {
	start := time.Now()
	attempt := store.ReplayAttempt{
		ID:        store.NewID("rep"),
		TargetURL: targetURL,
		Method:    method,
		Timestamp: start.UTC(),
	}

	outReq, err := http.NewRequest(method, targetURL, strings.NewReader(body))
	if err != nil {
		attempt.Error = err.Error()
		attempt.DurationMs = time.Since(start).Milliseconds()
		updated, _ := s.store.AddReplay(deliveryID, attempt)
		s.broadcast("refresh", nil)
		return attempt, updated
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Content-Length") {
			continue
		}
		outReq.Header.Set(k, v)
	}
	outReq.Header.Set("X-HookLab-Replay", "true")

	resp, err := s.client.Do(outReq)
	attempt.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		attempt.Error = err.Error()
	} else {
		defer resp.Body.Close()
		attempt.StatusCode = resp.StatusCode
		rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		attempt.ResponseBody = string(rb)
		rh := make(map[string]string, len(resp.Header))
		for k, vals := range resp.Header {
			rh[k] = strings.Join(vals, ", ")
		}
		attempt.RespHeaders = rh
	}
	updated, _ := s.store.AddReplay(deliveryID, attempt)
	s.broadcast("refresh", nil)
	return attempt, updated
}

func (s *Server) handleTheme(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]string{"theme": s.store.Theme()})
	case http.MethodPost, http.MethodPut:
		var body struct {
			Theme string `json:"theme"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
		if err := s.store.SetTheme(body.Theme); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"theme": body.Theme})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.store.Undo(); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.broadcast("refresh", nil)
	undo, redo := s.store.UndoCounts()
	writeJSON(w, http.StatusOK, map[string]any{"status": "undone", "undo_depth": undo, "redo_depth": redo})
}

func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err := s.store.Redo(); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.broadcast("refresh", nil)
	undo, redo := s.store.UndoCounts()
	writeJSON(w, http.StatusOK, map[string]any{"status": "redone", "undo_depth": undo, "redo_depth": redo})
}

func buildCurl(d store.Delivery) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("curl -X %s 'http://localhost:8787%s'", d.Method, d.Path))
	keys := make([]string, 0, len(d.Headers))
	for k := range d.Headers {
		if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Host") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(fmt.Sprintf(" \\\n  -H '%s: %s'", k, strings.ReplaceAll(d.Headers[k], "'", "'\\''")))
	}
	if d.Body != "" {
		b.WriteString(fmt.Sprintf(" \\\n  -d '%s'", strings.ReplaceAll(d.Body, "'", "'\\''")))
	}
	return b.String()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
