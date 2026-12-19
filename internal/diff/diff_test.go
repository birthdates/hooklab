package diff

import "testing"

func TestLines(t *testing.T) {
	a := "{\n  \"status\": \"pending\",\n  \"amount\": 100\n}"
	b := "{\n  \"status\": \"paid\",\n  \"amount\": 100,\n  \"currency\": \"usd\"\n}"
	res := Lines(a, b)
	if res.Added == 0 || res.Removed == 0 || res.Equal == 0 {
		t.Fatalf("unexpected diff counts: %+v", res)
	}
	if len(res.Lines) == 0 {
		t.Fatal("expected diff lines")
	}
}

func TestLinesIdentical(t *testing.T) {
	res := Lines("a\nb\nc", "a\nb\nc")
	if res.Added != 0 || res.Removed != 0 || res.Equal != 3 {
		t.Fatalf("expected 3 equal lines, got %+v", res)
	}
}

func BenchmarkLines(b *testing.B) {
	a := "{\n  \"id\": \"evt_1\",\n  \"type\": \"push\",\n  \"ref\": \"refs/heads/main\",\n  \"commits\": 1\n}"
	c := "{\n  \"id\": \"evt_2\",\n  \"type\": \"push\",\n  \"ref\": \"refs/heads/dev\",\n  \"commits\": 3\n}"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Lines(a, c)
	}
}
