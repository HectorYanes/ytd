package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHistoryRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	entries := []HistoryEntry{{URL: "https://example.test/a", Title: "A", Status: "done", FinishedAt: "2026-12-28T10:00:00Z", Path: "/tmp/a.mp4", Size: "10MiB"}}
	if err := SaveHistory(path, entries); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, warning := LoadHistory(path)
	if warning != "" {
		t.Fatalf("warning: %q", warning)
	}
	if len(got) != 1 || got[0].URL != entries[0].URL || got[0].Status != "done" {
		t.Fatalf("got = %+v", got)
	}
}

func TestLoadHistoryMissingOrCorrupt(t *testing.T) {
	got, warning := LoadHistory(filepath.Join(t.TempDir(), "missing.json"))
	if warning != "" || len(got) != 0 {
		t.Fatalf("missing: got=%+v warning=%q", got, warning)
	}
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, warning = LoadHistory(path)
	if len(got) != 0 || warning == "" {
		t.Fatalf("corrupt: got=%+v warning=%q", got, warning)
	}
}
