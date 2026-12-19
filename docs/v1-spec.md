# ContextQ v1 behavior

This reference describes the local filesystem implementation. For examples, see the [CLI walkthrough](cli.md) or the [MCP tool reference](mcp.md#tool-reference).

## Queues, keys and attempts

A queue has a UUID, an optional name, required instructions (`context`), and creation and update times. The instructions stay the same for the life of the queue. Names can repeat. Use a UUID or an exact, unique name to select a queue.

A **key** is a nonblank string such as a file path or issue number. ContextQ treats it as text. It does not interpret paths or check whether a file exists.

Each push creates a new **attempt** (item lifecycle) with its own UUID. The key identifies the task. The item ID identifies one attempt. For example, if a worker retries `intro.md`, the file keeps its key but gets a new item ID.

## States

| Current state | Operation | Next state |
|---|---|---|
| New attempt | Push | `AVAILABLE` |
| `AVAILABLE` | Pop | `CLAIMED` |
| `AVAILABLE` | Cancel | `CANCELED` |
| `CLAIMED` | Report success | `DONE` |
| `CLAIMED` | Report failure | `FAILED` |
| `CLAIMED` | Cancel | `CANCELED` |

These are the only allowed changes. A final state (`DONE`, `FAILED` or `CANCELED`) ends that attempt. To retry, push the key again.

## Queue semantics

### Push

ContextQ rejects a key if an `AVAILABLE` attempt for that key already exists in the queue. It permits a new push while an earlier attempt is `CLAIMED`. To avoid overlapping work, wait for all earlier attempts for that key to finish.

The [input limits](mcp.md#enqueue-work-safely) apply to both the CLI and MCP. The MCP tool `item_push_many` accepts a nonempty array of distinct keys. The store checks the input and existing available items before it appends the batch. A validation failure adds no items. A crash or disk error can interrupt a write. Inspect the journal through the item tools before retrying.

### Pop

The store claims the first available item in journal order. This preserves first-in, first-out (FIFO) order even when timestamps match. A retry goes to the back of the queue. The store selects the item and records the claim under one exclusive lock. A read or list operation never reserves an item.

A successful pop can record a worker label and a request ID. Within a queue, repeating a nonempty request ID with the same worker label returns the original claim while it is active. If that claim has ended, the request fails with `no_active_lifecycle`. An empty pop does not reserve a request ID. The worker label defaults to an empty string.

Claims stay active until someone reports an outcome. Closing a session does not release a claim.

### Update

MCP requires both the key and item ID. The CLI accepts `--item-id`. If supplied, the ID must belong to an active attempt for that key in the selected queue. The store checks the ID and state under the queue lock. It never substitutes a newer ID.

Without `--item-id` the CLI selects the most recent active attempt for that key. Use the explicit ID for concurrent work. A worker label provides information only. It does not restrict updates.

### Read and list

- Queue totals count all attempts, including retries. The five state counts add up to `total_items`.
- The item list shows attempts in enqueue order. The store applies the state and key filters before the limit.
- An item read returns the most recent attempt for a key, even if an older attempt is still active. JSON also includes all attempts and their events.
- History returns all events for the key in journal order. A key with no history returns an empty list.

## CLI

Use `contextq <command> --help` to inspect flags. Brackets indicate optional arguments.

```text
contextq queue list
contextq queue create <context> [--name <name>]
contextq queue read <queue>
contextq queue destroy <queue> -f

contextq item push <queue> <key>
contextq item pop <queue> [--worker <label>] [--request-id <id>]
contextq item list <queue> [--state <state>] [--key <key>] [--limit <n>]
contextq item read <queue> <key>
contextq item update <queue> <key> <state> [--item-id <id> [--note <text>]]
contextq item history <queue> <key>

contextq mcp
```

Queue creation prints the queue UUID by default. Queue listing shows the most recently updated queues first. Destruction requires `-f` and permanently removes the queue directory without prompting.

Use `--json` for scripts. The CLI writes results to stdout and errors to stderr. Failed commands exit with a nonzero status. The MCP server reserves stdout for protocol messages.

## Config discovery

The CLI and MCP server use the same order of precedence. An explicit `--root` overrides `--config`. Otherwise ContextQ checks the current working directory and each parent for `contextq.config`. If it finds no config, it uses `./contextq/`. A config file must contain a nonempty `root` string. See [storage path examples](mcp.md#troubleshooting).

## Storage and concurrency

The [store interface](../internal/store/store.go) separates the CLI and MCP tools from the [filesystem implementation](../internal/fsstore/store.go). Each queue has its own directory under the storage root.

```text
queues/
  <queue-id>/
    queue.json
    events.jsonl
locks/
  <queue-id>.lock
```

Lock files remain after queue deletion so waiting operations continue to use the same lock. After acquiring it, the store checks that the queue still exists. If deletion won the lock, a pending operation returns `queue_not_found`. Leave lock files in place while any client is running.

`queue.json` holds queue metadata. The store derives counts and item states from `events.jsonl`. It takes a shared lock to read the journal and an exclusive lock to change it. Writers flush events before releasing the lock. Queue metadata updates use a temporary file and rename. The store flushes the file before renaming it. On Windows it skips the directory flush after a rename or journal creation because the directory handle lacks write access.

The journal contains one JSON object per line. The first event is `QUEUE_CREATED`. Item events are `ITEM_PUSHED`, `ITEM_CLAIMED`, `ITEM_DONE`, `ITEM_FAILED` and `ITEM_CANCELED`. Each item event includes the resulting state. The latest event for an item ID determines its state. Claim metadata can include `worker` and `request_id`. Outcome metadata can include `note`.

For example, the following event records a new attempt. The example uses line breaks for readability.

```json
{
  "event_id": "643a6823-6a47-41da-9b88-fa6a8b84b824",
  "event_type": "ITEM_PUSHED",
  "queue_id": "9f8b6d35-3d7d-46fb-8d4b-7d770a9718f1",
  "item_id": "d5ce2a29-f818-4af4-a9ef-5bb7ab7f01c9",
  "key": "colors.txt",
  "state": "AVAILABLE",
  "timestamp": "2026-05-16T21:00:00Z",
  "metadata": {"state": "AVAILABLE"}
}
```

## Error codes

| Code | Meaning |
|---|---|
| `queue_not_found` | The selected store has no matching queue. |
| `queue_name_ambiguous` | Multiple queues share that name. Use the UUID. |
| `duplicate_available_key` | The key is already available or appears twice in a batch. |
| `no_available_items` | No item was available when the worker tried to claim one. |
| `invalid_state_transition` | The requested change is invalid for the current state. |
| `no_active_lifecycle` | No active attempt matches the update, a replayed claim ended, or a read found no attempt for the key. |
| `force_required` | The caller did not confirm permanent deletion. |
| `error` | Another error occurred. Read the error message for details. |

## Scope

ContextQ coordinates processes on one machine. The local server uses stdio. It has no remote transport, scheduling service, automatic claim expiry, or background workers. The host controls agent execution.
