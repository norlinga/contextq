package fsstore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/norlinga/contextq/internal/domain"
)

// JSON can escape one byte as six. Even with maximum metadata, new
// events leave 4 KiB for the envelope within the original 64 KiB limit.
// Allow larger lines for transitions on keys written by older releases.
const (
	maxKeyBytes       = 8192
	maxWorkerBytes    = 1024
	maxRequestIDBytes = 1024
	maxNoteBytes      = 2048
	maxLineBytes      = 128 * 1024
)

func appendEvent(path string, events ...domain.ItemEvent) error {
	var data strings.Builder
	encoder := json.NewEncoder(&data)
	for _, event := range events {
		start := data.Len()
		if err := encoder.Encode(event); err != nil {
			return err
		}
		if data.Len()-start >= maxLineBytes {
			return fmt.Errorf("event exceeds journal line limit")
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	createdFile := false
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		createdFile = true
	} else if err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.WriteString(data.String()); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if createdFile {
		return syncDir(dir)
	}
	return nil
}

func readEvents(path string) ([]domain.ItemEvent, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var events []domain.ItemEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, maxLineBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event domain.ItemEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func itemEvent(queueID, itemID, key string, typ domain.EventType, state domain.ItemState, t time.Time) domain.ItemEvent {
	return domain.ItemEvent{
		ID:        uuid.NewString(),
		Type:      typ,
		QueueID:   queueID,
		ItemID:    itemID,
		Key:       key,
		State:     state,
		CreatedAt: t,
		Metadata: map[string]any{
			"state": string(state),
		},
	}
}
