package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// HistoryVersion is the schema of the history file.
const HistoryVersion = 1

// HistoryEntry is one finished/closed download record.
type HistoryEntry struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	FinishedAt string `json:"finished_at"`
	Path       string `json:"path,omitempty"`
	Size       string `json:"size,omitempty"`
	Error      string `json:"error,omitempty"`
}

type historyFile struct {
	Version int            `json:"version"`
	Entries []HistoryEntry `json:"entries"`
}

// HistoryPath is the per-user history file, beside the queue.
func HistoryPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(StateDir(runtime.GOOS, home, environ()), "history.json"), nil
}

// LoadHistory reads the history file. A missing or corrupt file never blocks startup.
func LoadHistory(path string) ([]HistoryEntry, string) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, fmt.Sprintf("history: cannot read %s: %v", path, err)
	}
	var file historyFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Sprintf("history: ignoring unreadable %s", filepath.Base(path))
	}
	out := make([]HistoryEntry, 0, len(file.Entries))
	for _, e := range file.Entries {
		e.URL = strings.TrimSpace(e.URL)
		if e.URL == "" {
			continue
		}
		out = append(out, e)
	}
	return out, ""
}

// SaveHistory writes the history file atomically.
func SaveHistory(path string, entries []HistoryEntry) error {
	payload, err := json.MarshalIndent(historyFile{Version: HistoryVersion, Entries: entries}, "", " ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return writeAtomic(path, payload, ".history-*.tmp")
}
