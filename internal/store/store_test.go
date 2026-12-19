package store

import (
	"path/filepath"
	"testing"
)

func TestOpenSeedsDemoAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooklab-data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if len(s.ListEndpoints()) < 3 {
		t.Fatalf("expected seeded endpoints, got %d", len(s.ListEndpoints()))
	}
	if len(s.ListDeliveries("", "")) < 4 {
		t.Fatalf("expected seeded deliveries, got %d", len(s.ListDeliveries("", "")))
	}

	d, err := s.AddDelivery(Delivery{
		Endpoint: "orders-api",
		Method:   "POST",
		Path:     "/in/orders-api",
		Body:     `{"ok":true}`,
	})
	if err != nil {
		t.Fatalf("AddDelivery failed: %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("re-Open failed: %v", err)
	}
	if _, ok := s2.GetDelivery(d.ID); !ok {
		t.Fatalf("expected delivery %s to persist", d.ID)
	}
}

func TestUndoRedo(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	initial := len(s.ListDeliveries("", ""))
	if initial == 0 {
		t.Fatal("expected demo deliveries")
	}
	first := s.ListDeliveries("", "")[0]
	if err := s.DeleteDelivery(first.ID); err != nil {
		t.Fatalf("DeleteDelivery failed: %v", err)
	}
	if got := len(s.ListDeliveries("", "")); got != initial-1 {
		t.Fatalf("expected %d deliveries, got %d", initial-1, got)
	}
	if err := s.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if got := len(s.ListDeliveries("", "")); got != initial {
		t.Fatalf("expected %d after undo, got %d", initial, got)
	}
	if err := s.Redo(); err != nil {
		t.Fatalf("Redo failed: %v", err)
	}
	if got := len(s.ListDeliveries("", "")); got != initial-1 {
		t.Fatalf("expected %d after redo, got %d", initial-1, got)
	}
}

func BenchmarkAddDelivery(b *testing.B) {
	s, _ := Open("")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = s.AddDelivery(Delivery{
			Endpoint: "orders-api",
			Method:   "POST",
			Path:     "/in/orders-api",
			Body:     `{"event":"bench","i":1}`,
		})
	}
}
