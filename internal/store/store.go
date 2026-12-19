package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/birthdates/hooklab/internal/sig"
)

var (
	ErrNotFound = errors.New("not found")
	ErrEmpty    = errors.New("nothing to undo")
)

// Endpoint defines a named webhook receiver endpoint.
type Endpoint struct {
	ID           string    `json:"id"`
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Description  string    `json:"description,omitempty"`
	Secret       string    `json:"secret,omitempty"`
	SigScheme    string    `json:"sig_scheme,omitempty"`
	SigHeader    string    `json:"sig_header,omitempty"`
	ForwardURL   string    `json:"forward_url,omitempty"`
	ForwardAuto  bool      `json:"forward_auto,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ReplayAttempt records one replay/forward execution.
type ReplayAttempt struct {
	ID           string            `json:"id"`
	TargetURL    string            `json:"target_url"`
	Method       string            `json:"method"`
	StatusCode   int               `json:"status_code"`
	DurationMs   int64             `json:"duration_ms"`
	ResponseBody string            `json:"response_body,omitempty"`
	RespHeaders  map[string]string `json:"resp_headers,omitempty"`
	Error        string            `json:"error,omitempty"`
	Timestamp    time.Time         `json:"timestamp"`
}

// Delivery represents one captured webhook request.
type Delivery struct {
	ID          string            `json:"id"`
	Endpoint    string            `json:"endpoint"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Query       string            `json:"query,omitempty"`
	Headers     map[string]string `json:"headers"`
	Body        string            `json:"body"`
	ContentType string            `json:"content_type"`
	SizeBytes   int               `json:"size_bytes"`
	RemoteAddr  string            `json:"remote_addr,omitempty"`
	Signature   sig.Result        `json:"signature"`
	Replays     []ReplayAttempt   `json:"replays,omitempty"`
	ReceivedAt  time.Time         `json:"received_at"`
}

// Rule defines an automated match/transform/forward rule.
type Rule struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	EndpointSlug string            `json:"endpoint_slug"` // empty or "*" matches all
	MatchHeader  string            `json:"match_header,omitempty"`
	MatchValue   string            `json:"match_value,omitempty"`
	BodyContains string            `json:"body_contains,omitempty"`
	TargetURL    string            `json:"target_url,omitempty"`
	AddHeaders   map[string]string `json:"add_headers,omitempty"`
	Enabled      bool              `json:"enabled"`
	CreatedAt    time.Time         `json:"created_at"`
}

// State is the persisted snapshot on disk.
type State struct {
	Endpoints  []Endpoint `json:"endpoints"`
	Deliveries []Delivery `json:"deliveries"`
	Rules      []Rule     `json:"rules"`
	Theme      string     `json:"theme"`
}

// Store is a thread-safe, durable local store with undo/redo support.
type Store struct {
	mu       sync.RWMutex
	path     string
	state    State
	undoBuf  []State
	redoBuf  []State
	maxUndo  int
	maxItems int
}

// Open loads the store from path, or initializes it with realistic demo data if missing.
func Open(path string) (*Store, error) {
	s := &Store{
		path:     path,
		maxUndo:  25,
		maxItems: 500,
	}

	if path != "" {
		data, err := os.ReadFile(path)
		if err == nil && len(data) > 0 {
			if err := json.Unmarshal(data, &s.state); err != nil {
				return nil, fmt.Errorf("failed to parse store %s: %w", path, err)
			}
			if s.state.Theme == "" {
				s.state.Theme = "dark"
			}
			return s, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("failed to read store %s: %w", path, err)
		}
	}

	s.seedDemo()
	if path != "" {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) seedDemo() {
	now := time.Now().UTC()
	ghSecret := "whsec_demo_github_2026"
	stripeSecret := "whsec_demo_stripe_2026"

	s.state = State{
		Theme: "dark",
		Endpoints: []Endpoint{
			{
				ID:          "ep_github",
				Slug:        "github-push",
				Name:        "GitHub Push & PRs",
				Description: "Repository push and pull_request events with HMAC-SHA256 verification.",
				Secret:      ghSecret,
				SigScheme:   "github",
				CreatedAt:   now.Add(-48 * time.Hour),
				UpdatedAt:   now.Add(-2 * time.Hour),
			},
			{
				ID:          "ep_stripe",
				Slug:        "stripe-billing",
				Name:        "Stripe Billing",
				Description: "Subscription invoices, payment intents, and webhook signature checks.",
				Secret:      stripeSecret,
				SigScheme:   "stripe",
				CreatedAt:   now.Add(-72 * time.Hour),
				UpdatedAt:   now.Add(-1 * time.Hour),
			},
			{
				ID:          "ep_slack",
				Slug:        "slack-events",
				Name:        "Slack Events API",
				Description: "Interactive app mentions and slash command callbacks.",
				CreatedAt:   now.Add(-24 * time.Hour),
				UpdatedAt:   now.Add(-30 * time.Minute),
			},
			{
				ID:          "ep_orders",
				Slug:        "orders-api",
				Name:        "Orders Microservice",
				Description: "Internal order.created / order.shipped event sink for local testing.",
				CreatedAt:   now.Add(-12 * time.Hour),
				UpdatedAt:   now.Add(-10 * time.Minute),
			},
		},
		Rules: []Rule{
			{
				ID:           "rule_1",
				Name:         "Tag Stripe Invoices",
				EndpointSlug: "stripe-billing",
				BodyContains: "invoice.paid",
				AddHeaders:   map[string]string{"X-HookLab-Rule": "invoice-paid"},
				Enabled:      true,
				CreatedAt:    now.Add(-20 * time.Hour),
			},
			{
				ID:           "rule_2",
				Name:         "GitHub Main Branch Alert",
				EndpointSlug: "github-push",
				MatchHeader:  "X-GitHub-Event",
				MatchValue:   "push",
				BodyContains: "refs/heads/main",
				AddHeaders:   map[string]string{"X-Priority": "high"},
				Enabled:      true,
				CreatedAt:    now.Add(-10 * time.Hour),
			},
		},
	}

	ghBody1 := prettyJSON(`{"ref":"refs/heads/main","repository":{"full_name":"acme/hooklab","private":false},"pusher":{"name":"liam","email":"liam@example.com"},"commits":[{"id":"a1b2c3d","message":"feat: add streaming SSE hub","added":["internal/server/sse.go"]}]}`)
	ghBody2 := prettyJSON(`{"ref":"refs/heads/main","repository":{"full_name":"acme/hooklab","private":false},"pusher":{"name":"liam","email":"liam@example.com"},"commits":[{"id":"e4f5g6h","message":"fix: trim trailing whitespace in signature header","modified":["internal/sig/verify.go"]}]}`)
	ghHeaders1 := map[string]string{
		"Content-Type":        "application/json",
		"User-Agent":          "GitHub-Hookshot/8a1f2c",
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "72d3162e-cc78-11e3-81ab-4c9367dc0958",
		"X-Hub-Signature-256": "sha256=" + sig.Sign([]byte(ghBody1), ghSecret, "sha256"),
	}
	ghHeaders2 := map[string]string{
		"Content-Type":        "application/json",
		"User-Agent":          "GitHub-Hookshot/8a1f2c",
		"X-GitHub-Event":      "push",
		"X-GitHub-Delivery":   "91c4821a-dd12-11e3-92bc-4c9367dc1201",
		"X-Hub-Signature-256": "sha256=" + sig.Sign([]byte(ghBody2), ghSecret, "sha256"),
	}

	ts := fmt.Sprintf("%d", now.Add(-18*time.Minute).Unix())
	stBody := prettyJSON(`{"id":"evt_3P9xK2LkdIwHu7ix","type":"invoice.paid","api_version":"2024-06-20","data":{"object":{"customer":"cus_Q7mL9x","amount_paid":4900,"currency":"usd","status":"paid","subscription":"sub_1P8aB2"}}}`)
	stSig := sig.Sign([]byte(ts+"."+stBody), stripeSecret, "sha256")
	stHeaders := map[string]string{
		"Content-Type":     "application/json",
		"User-Agent":       "Stripe/1.0 (+https://stripe.com/docs/webhooks)",
		"Stripe-Signature": "t=" + ts + ",v1=" + stSig,
	}

	slBody := prettyJSON(`{"token":"demo","team_id":"T0123ABC","event":{"type":"app_mention","user":"U9876XYZ","text":"<@hooklab> deploy staging","channel":"C04DEVS","ts":"1734561200.000200"}}`)
	slHeaders := map[string]string{
		"Content-Type": "application/json",
		"User-Agent":   "Slackbot 1.0 (+https://api.slack.com/robots)",
	}

	ordBody := prettyJSON(`{"event":"order.created","order_id":"ord_90421","customer_email":"maya@example.com","total_cents":12850,"items":[{"sku":"HL-PRO-1Y","qty":1}]}`)
	ordHeaders := map[string]string{
		"Content-Type":     "application/json",
		"X-Correlation-ID": "req_8f2a10c9",
		"X-Service":        "orders-svc/2.4.1",
	}

	s.state.Deliveries = []Delivery{
		{
			ID:          "del_1005",
			Endpoint:    "github-push",
			Method:      "POST",
			Path:        "/in/github-push",
			Headers:     ghHeaders2,
			Body:        ghBody2,
			ContentType: "application/json",
			SizeBytes:   len(ghBody2),
			RemoteAddr:  "140.82.115.42:54321",
			Signature:   sig.Verify(ghHeaders2, []byte(ghBody2), ghSecret, "github", ""),
			ReceivedAt:  now.Add(-4 * time.Minute),
		},
		{
			ID:          "del_1004",
			Endpoint:    "stripe-billing",
			Method:      "POST",
			Path:        "/in/stripe-billing",
			Headers:     stHeaders,
			Body:        stBody,
			ContentType: "application/json",
			SizeBytes:   len(stBody),
			RemoteAddr:  "54.187.174.169:41022",
			Signature:   sig.Verify(stHeaders, []byte(stBody), stripeSecret, "stripe", ""),
			ReceivedAt:  now.Add(-18 * time.Minute),
		},
		{
			ID:          "del_1003",
			Endpoint:    "slack-events",
			Method:      "POST",
			Path:        "/in/slack-events",
			Headers:     slHeaders,
			Body:        slBody,
			ContentType: "application/json",
			SizeBytes:   len(slBody),
			RemoteAddr:  "34.230.18.9:38910",
			Signature:   sig.Result{Checked: false, Message: "no secret configured"},
			ReceivedAt:  now.Add(-36 * time.Minute),
		},
		{
			ID:          "del_1002",
			Endpoint:    "github-push",
			Method:      "POST",
			Path:        "/in/github-push",
			Headers:     ghHeaders1,
			Body:        ghBody1,
			ContentType: "application/json",
			SizeBytes:   len(ghBody1),
			RemoteAddr:  "140.82.115.41:51104",
			Signature:   sig.Verify(ghHeaders1, []byte(ghBody1), ghSecret, "github", ""),
			ReceivedAt:  now.Add(-75 * time.Minute),
		},
		{
			ID:          "del_1001",
			Endpoint:    "orders-api",
			Method:      "POST",
			Path:        "/in/orders-api",
			Headers:     ordHeaders,
			Body:        ordBody,
			ContentType: "application/json",
			SizeBytes:   len(ordBody),
			RemoteAddr:  "127.0.0.1:61240",
			Signature:   sig.Result{Checked: false, Message: "no secret configured"},
			ReceivedAt:  now.Add(-2 * time.Hour),
		},
	}
}

func prettyJSON(raw string) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(raw), "", "  "); err != nil {
		return raw
	}
	return buf.String()
}

func NewID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func cloneState(s State) State {
	raw, _ := json.Marshal(s)
	var out State
	_ = json.Unmarshal(raw, &out)
	return out
}

func (s *Store) pushUndoLocked() {
	s.undoBuf = append(s.undoBuf, cloneState(s.state))
	if len(s.undoBuf) > s.maxUndo {
		s.undoBuf = s.undoBuf[len(s.undoBuf)-s.maxUndo:]
	}
	s.redoBuf = nil
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// ListEndpoints returns all endpoints sorted by name.
func (s *Store) ListEndpoints() []Endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Endpoint, len(s.state.Endpoints))
	copy(out, s.state.Endpoints)
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// GetEndpoint returns an endpoint by slug.
func (s *Store) GetEndpoint(slug string) (Endpoint, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ep := range s.state.Endpoints {
		if ep.Slug == slug {
			return ep, true
		}
	}
	return Endpoint{}, false
}

// UpsertEndpoint creates or updates an endpoint by slug.
func (s *Store) UpsertEndpoint(ep Endpoint) (Endpoint, error) {
	ep.Slug = strings.TrimSpace(strings.ToLower(ep.Slug))
	if ep.Slug == "" {
		return Endpoint{}, errors.New("endpoint slug is required")
	}
	if ep.Name == "" {
		ep.Name = ep.Slug
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndoLocked()
	now := time.Now().UTC()
	for i := range s.state.Endpoints {
		if s.state.Endpoints[i].Slug == ep.Slug {
			ep.ID = s.state.Endpoints[i].ID
			ep.CreatedAt = s.state.Endpoints[i].CreatedAt
			ep.UpdatedAt = now
			s.state.Endpoints[i] = ep
			return ep, s.saveLocked()
		}
	}
	if ep.ID == "" {
		ep.ID = NewID("ep")
	}
	ep.CreatedAt = now
	ep.UpdatedAt = now
	s.state.Endpoints = append(s.state.Endpoints, ep)
	return ep, s.saveLocked()
}

// DeleteEndpoint removes an endpoint by slug.
func (s *Store) DeleteEndpoint(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, ep := range s.state.Endpoints {
		if ep.Slug == slug {
			idx = i
			break
		}
	}
	if idx == -1 {
		return ErrNotFound
	}
	s.pushUndoLocked()
	s.state.Endpoints = append(s.state.Endpoints[:idx], s.state.Endpoints[idx+1:]...)
	return s.saveLocked()
}

// ListDeliveries returns deliveries filtered by optional endpoint slug and search query.
func (s *Store) ListDeliveries(endpoint, query string) []Delivery {
	s.mu.RLock()
	defer s.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Delivery, 0, len(s.state.Deliveries))
	for _, d := range s.state.Deliveries {
		if endpoint != "" && endpoint != "all" && d.Endpoint != endpoint {
			continue
		}
		if q != "" {
			hay := strings.ToLower(d.ID + " " + d.Endpoint + " " + d.Method + " " + d.Body)
			matched := strings.Contains(hay, q)
			if !matched {
				for k, v := range d.Headers {
					if strings.Contains(strings.ToLower(k+" "+v), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

// GetDelivery finds a delivery by ID.
func (s *Store) GetDelivery(id string) (Delivery, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, d := range s.state.Deliveries {
		if d.ID == id {
			return d, true
		}
	}
	return Delivery{}, false
}

// AddDelivery prepends a newly captured delivery and trims to maxItems.
func (s *Store) AddDelivery(d Delivery) (Delivery, error) {
	if d.ID == "" {
		d.ID = NewID("del")
	}
	if d.ReceivedAt.IsZero() {
		d.ReceivedAt = time.Now().UTC()
	}
	if d.SizeBytes == 0 {
		d.SizeBytes = len(d.Body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Deliveries = append([]Delivery{d}, s.state.Deliveries...)
	if len(s.state.Deliveries) > s.maxItems {
		s.state.Deliveries = s.state.Deliveries[:s.maxItems]
	}
	return d, s.saveLocked()
}

// DeleteDelivery deletes a single delivery by ID (undoable).
func (s *Store) DeleteDelivery(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, d := range s.state.Deliveries {
		if d.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return ErrNotFound
	}
	s.pushUndoLocked()
	s.state.Deliveries = append(s.state.Deliveries[:idx], s.state.Deliveries[idx+1:]...)
	return s.saveLocked()
}

// ClearDeliveries removes all deliveries (or only those for an endpoint). Undoable.
func (s *Store) ClearDeliveries(endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndoLocked()
	if endpoint == "" || endpoint == "all" {
		s.state.Deliveries = nil
	} else {
		kept := s.state.Deliveries[:0]
		for _, d := range s.state.Deliveries {
			if d.Endpoint != endpoint {
				kept = append(kept, d)
			}
		}
		s.state.Deliveries = kept
	}
	return s.saveLocked()
}

// AddReplay appends a replay attempt to a delivery.
func (s *Store) AddReplay(deliveryID string, attempt ReplayAttempt) (Delivery, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Deliveries {
		if s.state.Deliveries[i].ID == deliveryID {
			if attempt.ID == "" {
				attempt.ID = NewID("rep")
			}
			if attempt.Timestamp.IsZero() {
				attempt.Timestamp = time.Now().UTC()
			}
			s.state.Deliveries[i].Replays = append([]ReplayAttempt{attempt}, s.state.Deliveries[i].Replays...)
			if err := s.saveLocked(); err != nil {
				return Delivery{}, err
			}
			return s.state.Deliveries[i], nil
		}
	}
	return Delivery{}, ErrNotFound
}

// ListRules returns all automation rules.
func (s *Store) ListRules() []Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Rule, len(s.state.Rules))
	copy(out, s.state.Rules)
	return out
}

// UpsertRule creates or updates a rule.
func (s *Store) UpsertRule(r Rule) (Rule, error) {
	if strings.TrimSpace(r.Name) == "" {
		return Rule{}, errors.New("rule name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushUndoLocked()
	if r.ID == "" {
		r.ID = NewID("rule")
		r.CreatedAt = time.Now().UTC()
		s.state.Rules = append(s.state.Rules, r)
	} else {
		found := false
		for i := range s.state.Rules {
			if s.state.Rules[i].ID == r.ID {
				r.CreatedAt = s.state.Rules[i].CreatedAt
				s.state.Rules[i] = r
				found = true
				break
			}
		}
		if !found {
			r.CreatedAt = time.Now().UTC()
			s.state.Rules = append(s.state.Rules, r)
		}
	}
	return r, s.saveLocked()
}

// DeleteRule removes a rule by ID.
func (s *Store) DeleteRule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, r := range s.state.Rules {
		if r.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return ErrNotFound
	}
	s.pushUndoLocked()
	s.state.Rules = append(s.state.Rules[:idx], s.state.Rules[idx+1:]...)
	return s.saveLocked()
}

// Theme returns the saved UI theme.
func (s *Store) Theme() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.state.Theme == "" {
		return "dark"
	}
	return s.state.Theme
}

// SetTheme persists the UI theme ("dark" or "light").
func (s *Store) SetTheme(theme string) error {
	if theme != "dark" && theme != "light" {
		return errors.New("theme must be dark or light")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Theme = theme
	return s.saveLocked()
}

// Undo reverts the last undoable mutation.
func (s *Store) Undo() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.undoBuf) == 0 {
		return ErrEmpty
	}
	s.redoBuf = append(s.redoBuf, cloneState(s.state))
	last := s.undoBuf[len(s.undoBuf)-1]
	s.undoBuf = s.undoBuf[:len(s.undoBuf)-1]
	s.state = last
	return s.saveLocked()
}

// Redo reapplies the last undone mutation.
func (s *Store) Redo() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.redoBuf) == 0 {
		return ErrEmpty
	}
	s.undoBuf = append(s.undoBuf, cloneState(s.state))
	last := s.redoBuf[len(s.redoBuf)-1]
	s.redoBuf = s.redoBuf[:len(s.redoBuf)-1]
	s.state = last
	return s.saveLocked()
}

// UndoCounts returns current undo and redo stack depths.
func (s *Store) UndoCounts() (int, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.undoBuf), len(s.redoBuf)
}
