package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/norlinga/contextq/internal/domain"
)

// Run the real command in a child process, without Go test output on stdout.
func TestMCPChild(t *testing.T) {
	if os.Getenv("CONTEXTQ_TEST_CHILD") != "1" {
		return
	}
	if Execute([]string{"mcp"}, os.Stdout, os.Stderr) != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

type args = map[string]any

func connectMCP(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-test.run=^TestMCPChild$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CONTEXTQ_TEST_CHILD=1")
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func call(t *testing.T, s *mcp.ClientSession, name string, input args, wantCode string) args {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	obj, ok := r.StructuredContent.(map[string]any)
	if !ok || r.IsError != (wantCode != "") || (r.IsError && obj["code"] != wantCode) {
		t.Fatalf("%s: want code %q, got %+v", name, wantCode, r)
	}
	return obj
}

func assertMCPIcons(t *testing.T, label string, icons []mcp.Icon, requireWebP bool) {
	t.Helper()
	if len(icons) == 0 {
		t.Fatalf("%s: missing icons", label)
	}
	var hasDataPNG, hasHTTPSSVG, hasHTTPSPNG, hasHTTPSWebP bool
	for _, icon := range icons {
		if len(icon.Sizes) == 0 {
			t.Fatalf("%s: icon %q missing sizes", label, icon.Source)
		}
		switch {
		case strings.HasPrefix(icon.Source, "data:image/png;base64,"):
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(icon.Source, "data:image/png;base64,"))
			if err != nil {
				t.Fatalf("%s: invalid base64 png icon: %v", label, err)
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("%s: invalid embedded png icon: %v", label, err)
			}
			if icon.MIMEType != "image/png" || cfg.Width != 48 || cfg.Height != 48 || icon.Sizes[0] != "48x48" {
				t.Fatalf("%s: unexpected embedded png icon: %+v (%dx%d)", label, icon, cfg.Width, cfg.Height)
			}
			hasDataPNG = true
		case strings.HasPrefix(icon.Source, "https://contextq.longship.dev/assets/icons/"):
			switch icon.MIMEType {
			case "image/svg+xml":
				hasHTTPSSVG = true
			case "image/png":
				hasHTTPSPNG = true
			case "image/webp":
				hasHTTPSWebP = true
			default:
				t.Fatalf("%s: unexpected mime type %q for %q", label, icon.MIMEType, icon.Source)
			}
		default:
			t.Fatalf("%s: unexpected icon source %q", label, icon.Source)
		}
	}
	if !hasDataPNG || !hasHTTPSSVG || !hasHTTPSPNG || (requireWebP && !hasHTTPSWebP) {
		t.Fatalf("%s: incomplete icon set (dataPNG=%v svg=%v png=%v webp=%v)", label, hasDataPNG, hasHTTPSSVG, hasHTTPSPNG, hasHTTPSWebP)
	}
}

func TestMCPTools(t *testing.T) {
	dir := t.TempDir()
	s := connectMCP(t, dir)
	info := s.InitializeResult().ServerInfo
	if info == nil || info.Name != "contextq" || info.Title != "ContextQ" || info.WebsiteURL != "https://contextq.longship.dev/" {
		t.Fatalf("unexpected serverInfo: %+v", info)
	}
	assertMCPIcons(t, "serverInfo", info.Icons, true)
	tools, err := s.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 11 {
		t.Fatal(tools.Tools)
	}
	for _, tool := range tools.Tools {
		if tool.OutputSchema == nil || tool.Annotations == nil || tool.InputSchema == nil {
			t.Fatalf("missing schema or annotations: %s", tool.Name)
		}
		assertMCPIcons(t, "tool "+tool.Name, tool.Icons, false)
	}
	call(t, s, "queue_list", args{}, "")
	call(t, s, "queue_create", args{"name": "jobs", "context": "test"}, "")
	q := args{"queue": "jobs"}
	call(t, s, "queue_read", args{"queue": "missing"}, "queue_not_found")
	k := args{"queue": "jobs", "key": "task"}
	call(t, s, "item_push", k, "")
	call(t, s, "item_push_many", args{"queue": "jobs", "keys": []string{"new", "task"}}, "duplicate_available_key")
	a := call(t, s, "item_pop", args{"queue": "jobs", "worker": "alice"}, "")
	empty := call(t, s, "item_pop", q, "no_available_items")
	if empty["summary"].(args)["claimed"] != json.Number("1") {
		t.Fatal(empty)
	}
	b := call(t, s, "item_push", k, "")
	update := args{"queue": "jobs", "key": "task", "item_id": a["id"], "state": "FAILED", "note": "broken"}
	call(t, s, "item_update", update, "")
	call(t, s, "item_update", update, "no_active_lifecycle")
	update["item_id"] = b["id"]
	call(t, s, "item_update", update, "invalid_state_transition")
	update["state"] = "CANCELED"
	call(t, s, "item_update", update, "")
	result := call(t, s, "item_list", args{"queue": "jobs", "state": "FAILED", "limit": 1}, "")
	failed := result["items"].([]any)[0].(args)
	if failed["worker"] != "alice" || failed["note"] != "broken" {
		t.Fatal(failed)
	}
	details := call(t, s, "item_read", k, "")
	if details["current"].(args)["id"] != b["id"] {
		t.Fatal(details)
	}
	if len(call(t, s, "item_history", k, "")["events"].([]any)) != 5 {
		t.Fatal("wrong event count")
	}
	call(t, s, "queue_destroy", args{"queue": "jobs", "force": false}, "force_required")
	call(t, s, "queue_destroy", args{"queue": "jobs", "force": true}, "")
	call(t, s, "queue_read", q, "queue_not_found")
}

func TestMCPFourProcessesShareCLIQueue(t *testing.T) {
	config := writeTestConfig(t)
	dir := filepath.Join(filepath.Dir(config), "nested")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(runCLI(t, "--config", config, "queue", "create", "validate each key"))
	keys := make([]string, 44)
	for i := range keys {
		keys[i] = fmt.Sprintf("ops/%02d.rb", i)
	}
	coordinator := connectMCP(t, dir)
	call(t, coordinator, "item_push_many", args{"queue": id, "keys": keys}, "")
	q := args{"queue": id}
	t.Run("workers", func(t *testing.T) {
		for i := range 4 {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				s := connectMCP(t, dir)
				t.Parallel()
				for {
					if call(t, s, "queue_read", q, "")["context"] != "validate each key" {
						t.Fatal("wrong context")
					}
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "item_pop", Arguments: args{"queue": id, "worker": t.Name()}})
					cancel()
					if err != nil {
						t.Fatal(err)
					}
					item := r.StructuredContent.(args)
					if r.IsError {
						if item["code"] != "no_available_items" {
							t.Fatal(item)
						}
						break
					}
					call(t, s, "item_update", args{"queue": id, "key": item["key"], "item_id": item["id"], "state": "DONE"}, "")
				}
			})
		}
	})
	var list []domain.Item
	raw := runCLI(t, "--config", config, "--json", "item", "list", id)
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != len(keys) {
		t.Fatal(len(list))
	}
	for i, item := range list {
		if item.Key != keys[i] || item.State != domain.ItemStateDone || item.Worker == "" {
			t.Fatal(item)
		}
	}
	restarted := connectMCP(t, dir)
	if call(t, restarted, "queue_read", q, "")["summary"].(args)["done"] != json.Number(fmt.Sprint(len(keys))) {
		t.Fatal("missing outcomes")
	}
}

func TestMCPContinuesCLIClaim(t *testing.T) {
	config := writeTestConfig(t)
	runCLI(t, "--config", config, "queue", "create", "work", "--name", "test")
	runCLI(t, "--config", config, "item", "push", "test", "task")
	claim := runCLI(t, "--config", config, "item", "pop", "test", "--worker", "one", "--request-id", "r1")
	s := connectMCP(t, filepath.Dir(config))
	item := call(t, s, "item_pop", args{"queue": "test", "worker": "one", "request_id": "r1"}, "")
	id := item["id"].(string)
	if !strings.HasPrefix(claim, id) {
		t.Fatal(claim)
	}
	runCLI(t, "--config", config, "item", "update", "test", "task", "DONE", "--item-id", id, "--note", "verified")
	current := call(t, s, "item_read", args{"queue": "test", "key": "task"}, "")["current"].(args)
	if current["note"] != "verified" || current["state"] != "DONE" {
		t.Fatal(current)
	}
}

func TestMCPInterruptedWorker(t *testing.T) {
	dir := t.TempDir()
	s := connectMCP(t, dir)
	call(t, s, "queue_create", args{"name": "tasks", "context": "work"}, "")
	call(t, s, "item_push_many", args{"queue": "tasks", "keys": []string{"a", "b"}}, "")
	request := args{"queue": "tasks", "worker": "w1", "request_id": "session-123:1"}
	first := call(t, s, "item_pop", request, "")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = connectMCP(t, dir)
	retry := call(t, s, "item_pop", request, "")
	if retry["id"] != first["id"] || retry["key"] != "a" {
		t.Fatal(retry)
	}
	call(t, s, "item_update", args{"queue": "tasks", "key": "a", "item_id": first["id"], "state": "CANCELED", "note": "worker stopped"}, "")
	call(t, s, "item_pop", request, "no_active_lifecycle")
	call(t, s, "item_push", args{"queue": "tasks", "key": "a"}, "")
	for _, key := range []string{"b", "a"} {
		item := call(t, s, "item_pop", args{"queue": "tasks"}, "")
		if item["key"] != key || item["id"] == first["id"] {
			t.Fatal(item)
		}
	}
}
