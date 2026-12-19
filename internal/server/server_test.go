package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/birthdates/hooklab/internal/sig"
	"github.com/birthdates/hooklab/internal/store"
)

func TestIngestAndReplay(t *testing.T) {
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	srv := New(st, "test")

	// Start a mock downstream target
	var receivedBody string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		receivedBody = buf.String()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"received":true}`))
	}))
	defer target.Close()

	// Ingest a signed GitHub webhook
	payload := []byte(`{"event":"push","ref":"refs/heads/main"}`)
	mac := "sha256=" + sig.Sign(payload, "whsec_demo_github_2026", "sha256")
	req := httptest.NewRequest(http.MethodPost, "/in/github-push", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", mac)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var ingestResp struct {
		ID        string     `json:"id"`
		Signature sig.Result `json:"signature"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ingestResp); err != nil {
		t.Fatalf("decode ingest resp: %v", err)
	}
	if !ingestResp.Signature.Valid {
		t.Fatalf("expected valid signature, got %+v", ingestResp.Signature)
	}

	// Replay it to the mock target
	replayPayload, _ := json.Marshal(map[string]any{
		"delivery_id": ingestResp.ID,
		"target_url":  target.URL,
	})
	rReq := httptest.NewRequest(http.MethodPost, "/api/replay", bytes.NewReader(replayPayload))
	rRec := httptest.NewRecorder()
	srv.ServeHTTP(rRec, rReq)
	if rRec.Code != http.StatusOK {
		t.Fatalf("expected replay 200, got %d: %s", rRec.Code, rRec.Body.String())
	}
	if receivedBody == "" {
		t.Fatal("expected downstream target to receive body")
	}
}
