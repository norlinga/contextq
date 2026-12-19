// Package mcpserver exposes queue tools independently of the transport.
package mcpserver

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

//go:embed assets/icon-48.png
var embeddedIcon48PNG []byte

const (
	websiteURL  = "https://contextq.longship.dev/"
	iconBaseURL = "https://contextq.longship.dev/assets/icons/"
)

var (
	embeddedPNG48Icon = mcp.Icon{
		Source:   "data:image/png;base64," + base64.StdEncoding.EncodeToString(embeddedIcon48PNG),
		MIMEType: "image/png",
		Sizes:    []string{"48x48"},
	}
	serverIcons = []mcp.Icon{
		embeddedPNG48Icon,
		{Source: iconBaseURL + "icon.svg", MIMEType: "image/svg+xml", Sizes: []string{"any"}},
		{Source: iconBaseURL + "icon-48.png", MIMEType: "image/png", Sizes: []string{"48x48"}},
		{Source: iconBaseURL + "icon-128.png", MIMEType: "image/png", Sizes: []string{"128x128"}},
		{Source: iconBaseURL + "icon-256.png", MIMEType: "image/png", Sizes: []string{"256x256"}},
		{Source: iconBaseURL + "icon-512.png", MIMEType: "image/png", Sizes: []string{"512x512"}},
		{Source: iconBaseURL + "icon-48.webp", MIMEType: "image/webp", Sizes: []string{"48x48"}},
		{Source: iconBaseURL + "icon-128.webp", MIMEType: "image/webp", Sizes: []string{"128x128"}},
	}
	toolIcons = []mcp.Icon{
		embeddedPNG48Icon,
		{Source: iconBaseURL + "icon.svg", MIMEType: "image/svg+xml", Sizes: []string{"any"}},
		{Source: iconBaseURL + "icon-48.png", MIMEType: "image/png", Sizes: []string{"48x48"}},
	}
)

type queueInput struct {
	Queue store.QueueRef `json:"queue" jsonschema:"Queue UUID or unique name. Prefer the UUID from queue_read."`
}
type createInput struct {
	Name    string `json:"name,omitempty"`
	Context string `json:"context" jsonschema:"Instructions shared with workers including scope and completion criteria."`
}
type destroyInput struct {
	queueInput
	Force bool `json:"force" jsonschema:"Must be true to permanently delete the queue and journal."`
}
type keyInput struct {
	queueInput
	Key string `json:"key" jsonschema:"Exact work key such as a project-relative path."`
}
type batchInput struct {
	queueInput
	Keys []string `json:"keys" jsonschema:"Distinct work keys in FIFO order."`
}
type popInput struct {
	RequestID string `json:"request_id,omitempty" jsonschema:"Unique per pop attempt. Reuse with the same worker only to retry a lost response."`
	queueInput
	Worker string `json:"worker,omitempty" jsonschema:"Optional worker label for diagnosing interrupted claims."`
}
type listInput struct {
	queueInput
	Key   string           `json:"key,omitempty"`
	State domain.ItemState `json:"state,omitempty"`
	Limit int              `json:"limit,omitempty" jsonschema:"Maximum items to return. Zero means all."`
}
type updateInput struct {
	keyInput
	ItemID string           `json:"item_id" jsonschema:"Exact id returned by item_pop or the available item being canceled."`
	State  domain.ItemState `json:"state"`
	Note   string           `json:"note,omitempty" jsonschema:"Brief outcome or reason for failure or cancellation."`
}
type queues struct {
	Queues []domain.Queue `json:"queues"`
}
type items struct {
	Items []domain.Item `json:"items"`
}
type history struct {
	Events []domain.ItemEvent `json:"events"`
}
type destruction struct {
	Destroyed bool `json:"destroyed"`
}
type batchResult struct {
	Count int `json:"count"`
}

// New binds every tool to one preconfigured store.
func New(st store.Store, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:        "contextq",
		Title:       "ContextQ",
		Description: "Coordinate local agents through durable FIFO work queues.",
		Version:     version,
		WebsiteURL:  websiteURL,
		Icons:       serverIcons,
	}, &mcp.ServerOptions{
		Instructions: "Read queue context before each pop. Only item_pop claims work. Use the returned id as item_id for updates. Never retry a lost pop blindly. No available items may mean workers are still active.",
	})
	add(s, "queue_list", "Discover local queues and their UUIDs.", read, func(ctx context.Context, _ struct{}) (queues, error) {
		q, err := st.ListQueues(ctx)
		return queues{q}, err
	})
	add(s, "queue_create", "Create a queue with required worker instructions. Save the returned id.", write, func(ctx context.Context, in createInput) (domain.Queue, error) {
		return st.CreateQueue(ctx, store.CreateQueueInput{Name: in.Name, Context: in.Context})
	})
	add(s, "queue_read", "Read instructions and counts across all lifecycles. Check claimed as well as available before declaring completion.", read, func(ctx context.Context, in queueInput) (domain.QueueDetails, error) {
		return st.GetQueue(ctx, in.Queue)
	})
	add(s, "queue_destroy", "Permanently delete a queue and its entire journal only on explicit user request.", destroy, func(ctx context.Context, in destroyInput) (destruction, error) {
		if !in.Force {
			return destruction{}, store.ErrForceRequired
		}
		err := st.DestroyQueue(ctx, in.Queue)
		return destruction{err == nil}, err
	})
	add(s, "item_push", "Enqueue one key. An AVAILABLE duplicate is rejected. Wait for earlier claims to finish to avoid overlapping work.", write, func(ctx context.Context, in keyInput) (domain.Item, error) {
		return st.PushItem(ctx, in.Queue, in.Key)
	})
	add(s, "item_push_many", "Enqueue distinct keys in order. Duplicate available keys reject the full batch before writing.", write, func(ctx context.Context, in batchInput) (batchResult, error) {
		batch, err := st.PushMany(ctx, in.Queue, in.Keys)
		return batchResult{len(batch)}, err
	})
	add(s, "item_pop", "Atomically claim the oldest available item. Save its id and key. Never repeat after a lost response without checking claims.", write, func(ctx context.Context, in popInput) (domain.Item, error) {
		item, err := st.PopAs(ctx, in.Queue, in.Worker, in.RequestID)
		if errors.Is(err, store.ErrNoAvailableItems) {
			if q, e := st.GetQueue(ctx, in.Queue); e == nil {
				return item, emptyQueue{err, q.Summary}
			}
		}
		return item, err
	})
	add(s, "item_list", "Inspect lifecycles in enqueue order, optionally filtered. Listing never claims work.", read, func(ctx context.Context, in listInput) (items, error) {
		if in.Limit < 0 {
			return items{}, fmt.Errorf("limit must be nonnegative")
		}
		list, err := st.ListItems(ctx, in.Queue, store.ListItemsFilter{Key: in.Key, State: in.State, Limit: in.Limit})
		return items{list}, err
	})
	add(s, "item_read", "Inspect the current lifecycle, previous lifecycles and events for a key.", read, func(ctx context.Context, in keyInput) (domain.ItemDetails, error) {
		return st.GetItem(ctx, in.Queue, in.Key)
	})
	add(s, "item_update", "Finish the exact claim as DONE, FAILED or CANCELED. AVAILABLE items may only be canceled.", write, func(ctx context.Context, in updateInput) (domain.Item, error) {
		return st.UpdateByID(ctx, in.Queue, in.Key, in.ItemID, in.State, in.Note)
	})
	add(s, "item_history", "Read the journal for a key across all retries.", read, func(ctx context.Context, in keyInput) (history, error) {
		events, err := st.GetItemHistory(ctx, in.Queue, in.Key)
		return history{events}, err
	})
	return s
}

type access int

const (
	read access = iota
	write
	destroy
)

type emptyQueue struct {
	error
	summary domain.QueueSummary
}

func (e emptyQueue) Unwrap() error { return e.error }

func add[I, O any](s *mcp.Server, name, description string, mode access, fn func(context.Context, I) (O, error)) {
	schema, err := jsonschema.For[I](nil)
	if err != nil {
		panic(err)
	}
	if state := schema.Properties["state"]; state != nil {
		state.Enum = []any{"DONE", "FAILED", "CANCELED"}
		if mode == read {
			state.Enum = append(state.Enum, "AVAILABLE", "CLAIMED")
		}
	}
	destructive, open := mode == destroy, false
	tool := &mcp.Tool{
		Name:        name,
		Description: description,
		InputSchema: schema,
		Icons:       toolIcons,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint: mode == read, DestructiveHint: &destructive, OpenWorldHint: &open,
		},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		out, err := fn(ctx, in)
		if err == nil {
			return nil, out, nil
		}
		payload := map[string]any{"code": store.ErrorCode(err), "error": err.Error()}
		if empty, ok := err.(emptyQueue); ok {
			payload["summary"] = empty.summary
		}
		data, _ := json.Marshal(payload)
		return &mcp.CallToolResult{IsError: true, StructuredContent: payload, Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, out, nil
	})
}
