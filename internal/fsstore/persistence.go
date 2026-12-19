package fsstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/norlinga/contextq/internal/domain"
)

func (s *Store) queueDir(id string) string {
	return filepath.Join(s.root, "queues", id)
}

func (s *Store) queuePath(id string) string {
	return filepath.Join(s.queueDir(id), "queue.json")
}

func (s *Store) eventsPath(id string) string {
	return filepath.Join(s.queueDir(id), "events.jsonl")
}

func readQueue(path string) (domain.Queue, error) {
	var q domain.Queue
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.Queue{}, err
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return domain.Queue{}, err
	}
	if _, err := uuid.Parse(q.ID); err != nil || q.ID != filepath.Base(filepath.Dir(path)) {
		return domain.Queue{}, fmt.Errorf("invalid queue ID in metadata")
	}
	return q, nil
}

func writeJSONFile(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(dir)
}
