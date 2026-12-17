package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxHistoryEntries = 1000
	EnvHistoryFile    = "ATHQ_HISTORY_FILE"
)

// HistoryEntry is one line of the history file: a query that was run.
type HistoryEntry struct {
	Time               time.Time `json:"time"`
	QueryExecutionID   string    `json:"query_execution_id"`
	WorkGroup          string    `json:"work_group,omitempty"`
	Database           string    `json:"database,omitempty"`
	State              string    `json:"state"`
	DataScannedInBytes int64     `json:"data_scanned_in_bytes"`
	Query              string    `json:"query"`
}

// HistoryPath is $ATHQ_HISTORY_FILE, or history.jsonl under the user cache
// directory.
func HistoryPath() (string, error) {
	if v := os.Getenv(EnvHistoryFile); v != "" {
		return v, nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("failed to locate the cache directory: %w", err)
	}
	return filepath.Join(dir, "athq", "history.jsonl"), nil
}

// AppendHistory adds one entry, keeping at most maxHistoryEntries lines. The
// file can hold query text, so it is written user readable only.
func AppendHistory(path string, e HistoryEntry) error {
	entries, err := readHistoryFile(path)
	if err != nil {
		return err
	}
	entries = append(entries, e)
	if len(entries) > maxHistoryEntries {
		entries = entries[len(entries)-maxHistoryEntries:]
	}

	return writeJSONLAtomic(path, func(enc *json.Encoder) error {
		for _, entry := range entries {
			if err := enc.Encode(entry); err != nil {
				return err
			}
		}
		return nil
	})
}

func readHistoryFile(path string) ([]HistoryEntry, error) {
	return readJSONLFile[HistoryEntry](path)
}

// ReadHistory returns the newest n entries, oldest first. n <= 0 returns all.
func ReadHistory(path string, n int) ([]HistoryEntry, error) {
	entries, err := readHistoryFile(path)
	if err != nil {
		return nil, err
	}
	if n > 0 && len(entries) > n {
		entries = entries[len(entries)-n:]
	}
	return entries, nil
}

// LastSucceeded returns the most recent successful execution.
func LastSucceeded(entries []HistoryEntry) (HistoryEntry, bool) {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].State == "SUCCEEDED" {
			return entries[i], true
		}
	}
	return HistoryEntry{}, false
}

// recordHistory appends e to the history file. A failure only warns, since
// the query itself has run by now.
func (s *Service) recordHistory(e HistoryEntry) {
	path, err := HistoryPath()
	if err != nil {
		return
	}
	if err := AppendHistory(path, e); err != nil {
		s.warn(err)
	}
}

// SummarizeQuery folds a query onto one line for the listing.
func SummarizeQuery(q string) string {
	fields := strings.Fields(q)
	return strings.Join(fields, " ")
}
