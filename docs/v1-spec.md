# contextq v1 Specification

## Purpose

`contextq` provides a local CLI and [stdio MCP server](mcp.md) for lightweight agent coordination.

It provides:

- named queues with required AI-facing context text
- FIFO work distribution over string keys
- durable event history for queue and item changes
- a default local, inspectable storage model with no background service

The tool is optimized for:

- multiple AI agents coordinating on the same body of work
- human operators inspecting, creating, and repairing queues
- simple local execution with predictable behavior

The tool is not intended to be:

- a distributed queue server
- a replacement for Redis, Postgres, or SQS
- a long-lived daemon

## Design Goals

- simple enough to use from shell scripts and agents
- inspectable enough for humans to debug directly from disk
- durable enough to recover current state from an event journal
- conservative about concurrency, using local locking and atomic updates
- extensible enough to add alternate backends later

## Core Concepts

### Queue

A queue is a durable container for:

- `id`: UUID
- `name`: optional human-readable name
- `context`: required text intended for agents
- metadata such as creation and modification timestamps

Queues are discoverable and listable.

### Key

A key is a string identifier for a unit of work within a queue.

Key uniqueness is scoped per queue.

A key may be re-enqueued multiple times over the lifetime of a queue. Each re-enqueue is a fresh FIFO entry at the back of the queue.

### Item Lifecycle

A queue key may have multiple lifecycles over time. To model that cleanly, `contextq` treats each enqueue as a distinct item instance.

Recommended logical model:

- `key`: the stable string value, such as a file path
- `item_id`: a UUID identifying one lifecycle instance of that key in that queue

Example:

- queue `Q1`
- key `pkg/foo/bar.go`
- first enqueue creates item `I1`
- later re-enqueue of the same key creates item `I2`

`I1` and `I2` share the same key string, but they are separate FIFO entries and have separate histories.

## States

The v1 item state machine is intentionally small:

- `AVAILABLE`: eligible to be claimed or popped
- `CLAIMED`: taken by an agent or user for active work
- `DONE`: completed successfully
- `FAILED`: work attempted but unsuccessful
- `CANCELED`: work intentionally invalidated or abandoned

### State Meaning

- `AVAILABLE` means the item is in the live queue.
- `CLAIMED` means the item is no longer available for another consumer.
- `DONE`, `FAILED`, and `CANCELED` are terminal for that item lifecycle.

### Valid Transitions

Allowed transitions in v1:

- `AVAILABLE -> CLAIMED`
- `AVAILABLE -> CANCELED`
- `CLAIMED -> DONE`
- `CLAIMED -> FAILED`
- `CLAIMED -> CANCELED`

Disallowed transitions in v1:

- terminal state to any other state
- `DONE -> AVAILABLE`
- `FAILED -> AVAILABLE`
- `CANCELED -> AVAILABLE`
- `AVAILABLE -> DONE`
- `AVAILABLE -> FAILED`

To retry work for a key, the caller should push the key again, creating a new item lifecycle in `AVAILABLE`.

## Queue Semantics

### FIFO

FIFO order is determined by enqueue order of item lifecycles, not by first appearance of a key value.

Re-enqueueing an old key creates a new item at the back of the queue.

### Duplicate Push Rules

When pushing a key into a queue:

- reject the push if there is already an `AVAILABLE` item for that same key in the same queue
- allow the push if the latest item for that key is not `AVAILABLE`

This preserves the rule that the same key cannot be concurrently available multiple times, while still allowing retries and later rework.

### Pop Semantics

`pop` is a convenience operation with queue semantics:

1. find the oldest `AVAILABLE` item in the queue
2. atomically transition it to `CLAIMED`
3. return the claimed item

This must happen in one storage transaction or one locked critical section. Journal insertion order defines FIFO, including simultaneous timestamps in a batch. A successful claim can carry optional worker and request identifiers for safe retries as described in the [MCP reference](mcp.md).

### Update Semantics

`update` changes the current state of a specific item or key lifecycle by appending a new event.

Because a key may have multiple lifecycles, the implementation should define one of the following clearly:

- `update <queue> <item-id> <STATE>` updates a specific lifecycle directly
- `update <queue> <key> <STATE>` updates the most recent active lifecycle for that key

The CLI uses the key form by default. Adding `--item-id <id>` requires that exact lifecycle to be active for the key. MCP requires both key and ID. Both paths resolve the lifecycle under the queue lock.

## CLI

The v1 command surface should be explicit and scriptable.

### Queue Commands

```bash
contextq queue list
contextq queue create "<context>" --name "My Queue"
contextq queue read <queue>
contextq queue destroy <queue> -f
```

Behavior:

- `queue list`: lists queues, sorted by most recently modified first
- `queue create`: creates a queue and returns its UUID
- `queue read`: shows queue metadata, context, item counts, and modification info
- `queue destroy`: removes a queue and its local data; requires `-f` and must not prompt interactively

Accepted queue references:

- queue UUID
- exact queue name, if unique

If a queue name is ambiguous, the command must fail and require UUID.

### Item Commands

```bash
contextq item push <queue> <key>
contextq item pop <queue>
contextq item list <queue> [--state <STATE>] [--key <KEY>] [--limit <N>]
contextq item read <queue> <key>
contextq item update <queue> <key> <STATE>
contextq item history <queue> <key>
```

Behavior:

- `item push`: creates a new `AVAILABLE` item lifecycle unless rejected by duplicate-available rule
- `item pop`: claims the next FIFO item and returns its details
- `item list`: lists items in the queue with optional filters
- `item read`: shows the most recent lifecycle state for the key and related metadata
- `item update`: transitions the current active lifecycle for the key to the provided state
- `item history`: shows all lifecycles and state transitions recorded for the key

### Output Format

Default output should be human-readable.

v1 should also support:

```bash
--json
```

This is important for agent and script integration.

### Config Discovery

`contextq` should discover config in this order:

1. `--config <path>` if provided
2. `contextq.config` in the current working directory
3. `contextq.config` in a detected session root
4. built-in defaults

The implementation may define session-root discovery conservatively at first. A practical v1 choice is:

- current directory only
- then walk upward until filesystem root looking for `contextq.config`

If no config is found, default to local filesystem storage under `./contextq/`.

The filesystem storage location must be configurable. v1 should support:

- `--root <path>` as an explicit command-line override
- `"root": "<path>"` in `contextq.config`
- `./contextq/` as the built-in default when neither is provided

Relative roots in config files are resolved relative to the config file directory. Relative roots passed through `--root` are resolved relative to the current working directory.

## Storage Strategy

## Recommendation

The v1 backend should be a local filesystem append-only journal.

SQLite is deferred until after v1. The v1 implementation should still keep a backend-oriented storage interface so a future SQLite backend can be added without changing the CLI command surface.

### Why Filesystem First

- no dependence on host-installed `sqlite3` tooling
- directly inspectable by humans and agents
- maps naturally to the event-journal model
- simplest default story for a local coordination tool

### Why Defer SQLite

- the filesystem journal is sufficient for the local, inspectable v1 goal
- backend selection would add configuration and test surface before the default backend is fully hardened
- SQLite remains a natural future backend, but it is not required for the initial contract

## Backend Interface

The Go code should define a storage interface around domain behavior, not around raw files or SQL.

Suggested interface shape:

```go
type Store interface {
    CreateQueue(ctx context.Context, input CreateQueueInput) (Queue, error)
    ListQueues(ctx context.Context, filter ListQueuesFilter) ([]Queue, error)
    GetQueue(ctx context.Context, ref QueueRef) (QueueDetails, error)
    DestroyQueue(ctx context.Context, ref QueueRef) error

    PushItem(ctx context.Context, ref QueueRef, key string) (Item, error)
    PopItem(ctx context.Context, ref QueueRef) (Item, error)
    ListItems(ctx context.Context, ref QueueRef, filter ListItemsFilter) ([]Item, error)
    GetItem(ctx context.Context, ref QueueRef, key string) (ItemDetails, error)
    UpdateItemState(ctx context.Context, ref QueueRef, key string, nextState ItemState) (Item, error)
    GetItemHistory(ctx context.Context, ref QueueRef, key string) ([]ItemEvent, error)
}
```

This keeps the CLI independent from backend mechanics.

## Event Model

The durable source of truth should be an append-only event journal.

Suggested event types:

- `QUEUE_CREATED`
- `QUEUE_DESTROYED`
- `ITEM_PUSHED`
- `ITEM_CLAIMED`
- `ITEM_DONE`
- `ITEM_FAILED`
- `ITEM_CANCELED`

Each event should include:

- `event_id`
- `event_type`
- `queue_id`
- `item_id`, when applicable
- `key`, when applicable
- `timestamp`
- optional metadata payload

Suggested JSON representation:

```json
{
  "event_id": "evt_123",
  "event_type": "ITEM_PUSHED",
  "queue_id": "9f8b6d35-3d7d-46fb-8d4b-7d770a9718f1",
  "item_id": "d5ce2a29-f818-4af4-a9ef-5bb7ab7f01c9",
  "key": "pkg/foo/bar.go",
  "timestamp": "2026-05-16T21:00:00Z",
  "metadata": {
    "state": "AVAILABLE"
  }
}
```

Current state is derived from the latest event for each item lifecycle.

## Default Filesystem Layout

Default root:

```text
./contextq/
```

Suggested v1 layout:

```text
contextq/
  config.json
  queues/
    <queue-id>/
      queue.json
      events.jsonl
      lock
```

### File Roles

- `queue.json`: queue metadata and cached summary fields
- `events.jsonl`: append-only journal for that queue
- `lock`: filesystem lock target used to serialize writes

Optional later optimization:

```text
      snapshot.json
```

This can cache materialized state for faster reads, but v1 does not require it.

## Filesystem Concurrency

The filesystem backend should:

- use a per-queue lock file
- hold the lock for all mutating operations
- append journal records durably before releasing the lock

For reads:

- plain reads are acceptable if they tolerate slightly stale views
- operations that must be exact, such as `pop`, must run under lock

Suggested approach in Go:

- open the queue lock file
- acquire an exclusive file lock
- read current state from journal or snapshot
- validate transition
- append event
- flush and release

The exact locking primitive may vary by platform, but the behavior should be consistent.

## Read Model

The system should materialize these derived concepts:

- queue summary:
  - total items ever pushed
  - currently available items
  - currently claimed items
  - terminal counts by state
  - last modified timestamp
- item current state:
  - latest state for the most recent lifecycle of a key
- item history:
  - all lifecycles and transitions for a key

## Error Handling

Expected v1 errors:

- queue not found
- queue name ambiguous
- duplicate available key
- no available items to pop
- invalid state transition
- attempt to update a key with no active lifecycle

Errors should be deterministic and compact.

With `--json`, errors should be machine-readable.

## Scope Boundaries

Explicitly out of scope for v1:

- remote server mode
- background worker process
- distributed leases or heartbeats
- visibility timeouts
- delayed scheduling
- multi-host consensus
- arbitrary payloads beyond string keys and queue context text
- SQLite or alternate storage backends

## Suggested v1 Implementation Order

1. define domain types and state machine
2. implement filesystem journal backend
3. implement CLI queue commands
4. implement CLI item commands
5. add `--json` output
6. harden filesystem concurrency and configurable root behavior

## Open Questions To Resolve In Code

- whether `item read` and `item update` should accept `item_id` as an advanced mode in addition to key
- whether queue names should be required to be unique
- whether destroyed queues should be hidden by default or soft-deleted only
- whether queue context should be immutable after creation in v1

## Recommended v1 Decisions

To keep v1 tight, I recommend:

- queue names are optional and not required to be unique
- queue context is immutable after creation
- destroyed queues are hard-deleted for filesystem backend when `-f` is provided
- advanced `item_id` operations can wait until v2 as long as internals model them explicitly
