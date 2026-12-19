package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/norlinga/contextq/internal/store"
)

func TestEveryExpectedErrorHasStableCode(t *testing.T) {
	for _, err := range store.ExpectedErrors {
		code := errorCode(err)
		if code == "" || code == "error" {
			t.Errorf("errorCode(%v) = %q, want stable non-default code", err, code)
		}
	}
}

func TestQueueAndItemCommands(t *testing.T) {
	configPath := writeTestConfig(t)

	createOut := runCLI(t, "--config", configPath, "queue", "create", "agent context", "--name", "work")
	queueID := strings.TrimSpace(createOut)
	if queueID == "" {
		t.Fatal("queue create returned empty queue id")
	}

	pushOut := runCLI(t, "--config", configPath, "item", "push", "work", "pkg/foo.go")
	if !strings.Contains(pushOut, "AVAILABLE") {
		t.Fatalf("item push output = %q, want AVAILABLE", pushOut)
	}

	popOut := runCLI(t, "--config", configPath, "--json", "item", "pop", queueID)
	var popped struct {
		Key   string `json:"key"`
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(popOut), &popped); err != nil {
		t.Fatalf("json pop output did not decode: %v", err)
	}
	if popped.Key != "pkg/foo.go" || popped.State != "CLAIMED" {
		t.Fatalf("popped item = (%q, %q), want pkg/foo.go CLAIMED", popped.Key, popped.State)
	}
}

func TestQueueDestroyRequiresForce(t *testing.T) {
	configPath := writeTestConfig(t)
	queueID := strings.TrimSpace(runCLI(t, "--config", configPath, "queue", "create", "agent context"))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := Execute([]string{"--config", configPath, "queue", "destroy", queueID}, &stdout, &stderr)
	if err == nil {
		t.Fatal("queue destroy without --force succeeded, want error")
	}
	if !strings.Contains(stderr.String(), "force required") {
		t.Fatalf("stderr = %q, want force required", stderr.String())
	}
}

func TestJSONErrorsAreMachineReadable(t *testing.T) {
	configPath := writeTestConfig(t)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := Execute([]string{"--config", configPath, "--json", "queue", "read", "missing"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("queue read missing succeeded, want error")
	}

	var response struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if decodeErr := json.Unmarshal(stderr.Bytes(), &response); decodeErr != nil {
		t.Fatalf("stderr did not decode as JSON: %v; stderr = %q", decodeErr, stderr.String())
	}
	if response.Code != "queue_not_found" {
		t.Fatalf("json code = %q, want queue_not_found", response.Code)
	}
	if response.Error != "queue not found" {
		t.Fatalf("json error = %q, want queue not found", response.Error)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
}

func TestItemListReadAndHistoryCommands(t *testing.T) {
	configPath := writeTestConfig(t)
	queueID := strings.TrimSpace(runCLI(t, "--config", configPath, "queue", "create", "agent context", "--name", "items"))
	runCLI(t, "--config", configPath, "item", "push", queueID, "pkg/foo.go")
	runCLI(t, "--config", configPath, "item", "push", queueID, "pkg/bar.go")
	runCLI(t, "--config", configPath, "item", "pop", queueID)

	listOut := runCLI(t, "--config", configPath, "--json", "item", "list", queueID, "--state", "available", "--limit", "1")
	var list []struct {
		Key   string `json:"key"`
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(listOut), &list); err != nil {
		t.Fatalf("item list JSON decode: %v", err)
	}
	if len(list) != 1 || list[0].Key != "pkg/bar.go" || list[0].State != "AVAILABLE" {
		t.Fatalf("filtered list = %+v, want one AVAILABLE pkg/bar.go", list)
	}

	readOut := runCLI(t, "--config", configPath, "--json", "item", "read", queueID, "pkg/foo.go")
	var read struct {
		Current struct {
			Key   string `json:"key"`
			State string `json:"state"`
		} `json:"current"`
	}
	if err := json.Unmarshal([]byte(readOut), &read); err != nil {
		t.Fatalf("item read JSON decode: %v", err)
	}
	if read.Current.Key != "pkg/foo.go" || read.Current.State != "CLAIMED" {
		t.Fatalf("item read current = %+v, want CLAIMED pkg/foo.go", read.Current)
	}

	historyOut := runCLI(t, "--config", configPath, "--json", "item", "history", queueID, "pkg/foo.go")
	var history []struct {
		Type string `json:"event_type"`
	}
	if err := json.Unmarshal([]byte(historyOut), &history); err != nil {
		t.Fatalf("item history JSON decode: %v", err)
	}
	if len(history) != 2 || history[0].Type != "ITEM_PUSHED" || history[1].Type != "ITEM_CLAIMED" {
		t.Fatalf("history = %+v, want push then claimed", history)
	}
}

func TestQueueListOrderingAndAmbiguousName(t *testing.T) {
	configPath := writeTestConfig(t)
	firstID := strings.TrimSpace(runCLI(t, "--config", configPath, "queue", "create", "first", "--name", "dup"))
	secondID := strings.TrimSpace(runCLI(t, "--config", configPath, "queue", "create", "second", "--name", "dup"))

	listOut := runCLI(t, "--config", configPath, "--json", "queue", "list")
	var queues []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(listOut), &queues); err != nil {
		t.Fatalf("queue list JSON decode: %v", err)
	}
	if len(queues) != 2 {
		t.Fatalf("queue count = %d, want 2", len(queues))
	}
	if queues[0].ID != secondID || queues[1].ID != firstID {
		t.Fatalf("queue order = %+v, want most recently modified first", queues)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := Execute([]string{"--config", configPath, "--json", "queue", "read", "dup"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("ambiguous queue read succeeded, want error")
	}
	var response struct {
		Code string `json:"code"`
	}
	if decodeErr := json.Unmarshal(stderr.Bytes(), &response); decodeErr != nil {
		t.Fatalf("ambiguous stderr did not decode: %v; stderr = %q", decodeErr, stderr.String())
	}
	if response.Code != "queue_name_ambiguous" {
		t.Fatalf("ambiguous code = %q, want queue_name_ambiguous", response.Code)
	}
}

func TestConfigDiscoveryWalksUpward(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "contextq.config")
	root := filepath.Join(dir, "data")
	if err := os.WriteFile(configPath, []byte(`{"root":"data"}`), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	child := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatalf("mkdir child: %v", err)
	}
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldwd); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	})
	if err := os.Chdir(child); err != nil {
		t.Fatalf("chdir child: %v", err)
	}

	_ = strings.TrimSpace(runCLI(t, "queue", "create", "agent context", "--name", "walk"))
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("discovered root was not created at %s: %v", root, err)
	}
}

func TestRootFlagOverridesConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "contextq.config")
	configRoot := filepath.Join(dir, "config-data")
	overrideRoot := filepath.Join(dir, "override-data")
	writeConfigFile(t, configPath, configRoot)

	_ = strings.TrimSpace(runCLI(t, "--config", configPath, "--root", overrideRoot, "queue", "create", "agent context"))
	if _, err := os.Stat(overrideRoot); err != nil {
		t.Fatalf("override root was not created: %v", err)
	}
	if _, err := os.Stat(configRoot); !os.IsNotExist(err) {
		t.Fatalf("config root stat error = %v, want not exist", err)
	}
}

func TestEmptyJSONListsAreArrays(t *testing.T) {
	configPath := writeTestConfig(t)
	queueListOut := runCLI(t, "--config", configPath, "--json", "queue", "list")
	if strings.TrimSpace(queueListOut) != "[]" {
		t.Fatalf("empty queue list = %q, want []", queueListOut)
	}

	queueID := strings.TrimSpace(runCLI(t, "--config", configPath, "queue", "create", "agent context"))
	itemListOut := runCLI(t, "--config", configPath, "--json", "item", "list", queueID)
	if strings.TrimSpace(itemListOut) != "[]" {
		t.Fatalf("empty item list = %q, want []", itemListOut)
	}
	historyOut := runCLI(t, "--config", configPath, "--json", "item", "history", queueID, "missing")
	if strings.TrimSpace(historyOut) != "[]" {
		t.Fatalf("empty history = %q, want []", historyOut)
	}
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if err := Execute(args, &stdout, &stderr); err != nil {
		t.Fatalf("Execute(%v) error = %v stderr = %q", args, err, stderr.String())
	}
	return stdout.String()
}

func writeTestConfig(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	configPath := filepath.Join(dir, "contextq.config")
	root := filepath.Join(dir, "data")
	writeConfigFile(t, configPath, root)
	return configPath
}

func writeConfigFile(t *testing.T, path, root string) {
	t.Helper()
	data, err := json.Marshal(configFile{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVersion(t *testing.T) {
	old := releaseVersion
	t.Cleanup(func() { releaseVersion = old })
	releaseVersion = "1.2.3"
	if got := runCLI(t, "--version"); strings.TrimSpace(got) != "contextq version 1.2.3" {
		t.Fatalf("unexpected version %q", got)
	}
}
