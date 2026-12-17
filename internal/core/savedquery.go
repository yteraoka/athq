package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const EnvSavedQueriesFile = "ATHQ_SAVED_QUERIES_FILE"

// SavedQuery is one query the TUI has put aside under a name.
type SavedQuery struct {
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	SavedAt     time.Time `json:"saved_at"`
	Query       string    `json:"query"`
}

// ConfigDir is $HOME/.config/athq, or the same directory under
// XDG_CONFIG_HOME when that is set. os.UserConfigDir is not used because it
// points at ~/Library/Application Support on macOS, and athq keeps its
// configuration in the same place on every platform.
func ConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "athq"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to locate the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "athq"), nil
}

func SavedQueriesPath() (string, error) {
	if v := os.Getenv(EnvSavedQueriesFile); v != "" {
		return v, nil
	}
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "queries.jsonl"), nil
}

// ReadSavedQueries returns the stored queries by name. Entries without a name
// cannot be picked, so they are dropped.
func ReadSavedQueries(path string) ([]SavedQuery, error) {
	items, err := readJSONLFile[SavedQuery](path)
	if err != nil {
		return nil, err
	}
	queries := make([]SavedQuery, 0, len(items))
	for _, q := range items {
		if strings.TrimSpace(q.Name) == "" {
			continue
		}
		queries = append(queries, q)
	}
	sortSavedQueries(queries)
	return queries, nil
}

func writeSavedQueries(path string, queries []SavedQuery) error {
	return writeJSONLAtomic(path, func(enc *json.Encoder) error {
		for _, q := range queries {
			if err := enc.Encode(q); err != nil {
				return err
			}
		}
		return nil
	})
}

// PutSavedQuery stores q, replacing an entry of the same name. It reports
// whether an existing entry was replaced.
func PutSavedQuery(path string, q SavedQuery) (bool, error) {
	q.Name = strings.TrimSpace(q.Name)
	q.Description = strings.TrimSpace(q.Description)
	if q.Name == "" {
		return false, fmt.Errorf("the name is empty")
	}
	if strings.TrimSpace(q.Query) == "" {
		return false, fmt.Errorf("the query is empty")
	}
	if q.SavedAt.IsZero() {
		q.SavedAt = time.Now()
	}

	queries, err := ReadSavedQueries(path)
	if err != nil {
		return false, err
	}
	replaced := false
	for i := range queries {
		if queries[i].Name == q.Name {
			queries[i] = q
			replaced = true
			break
		}
	}
	if !replaced {
		queries = append(queries, q)
	}
	sortSavedQueries(queries)
	return replaced, writeSavedQueries(path, queries)
}

// sortSavedQueries orders by name so the picker looks the same every time.
func sortSavedQueries(queries []SavedQuery) {
	sort.SliceStable(queries, func(i, j int) bool { return queries[i].Name < queries[j].Name })
}
