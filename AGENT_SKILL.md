---
name: contextq
description: Use when coordinating local multi-agent work with contextq queues, including creating queues, reading queue context, pushing work keys, claiming FIFO items, updating item state, and inspecting item history.
---

# contextq Agent Skill

`contextq` is an AI-agent-facing local coordination tool. Use it when multiple agents or scripts need to share work state through named queues, FIFO item claims, and durable item history.

## Core Rules

- Read the queue before acting on it. Queue context is agent-facing task guidance.
- Read the queue again immediately before claiming work. Other agents may have changed queue state since your last read.
- Claim work with `item pop`; do not choose from `item list` and assume it is still available.
- Update the item you claimed as soon as its outcome is known: `DONE`, `FAILED`, or `CANCELED`.
- Use `--json` when parsing command output programmatically.
- Use stable string keys for work items, such as file paths, issue IDs, or task IDs.
- Do not push duplicate available work for the same key. Re-push a key only after its latest lifecycle is terminal.

## Setup

Prefer a project-local config so all agents share the same root:

```sh
cat > contextq.config <<'JSON'
{
  "root": ".contextq-data"
}
JSON
```

If no config is present, `contextq` defaults to `./contextq/`.

## Queue Workflow

List queues:

```sh
contextq queue list
```

Create a queue with required agent context:

```sh
contextq queue create "Refactor these files carefully. Preserve public behavior and update tests." --name refactor
```

Read queue context and counts:

```sh
contextq queue read refactor
```

Use JSON for machine-readable queue details:

```sh
contextq --json queue read refactor
```

Destroy a queue only when intentionally cleaning up shared state:

```sh
contextq queue destroy refactor -f
```

## Item Workflow

Add work items by key:

```sh
contextq item push refactor internal/cli/root.go
contextq item push refactor internal/fsstore/store.go
```

Before claiming, refresh the queue:

```sh
contextq queue read refactor
```

Claim the oldest available item atomically:

```sh
contextq item pop refactor
```

Read the latest lifecycle for a key:

```sh
contextq item read refactor internal/cli/root.go
```

List items, optionally filtered:

```sh
contextq item list refactor
contextq item list refactor --state AVAILABLE
contextq item list refactor --key internal/cli/root.go
contextq item list refactor --limit 10
```

Update the active lifecycle for the key you claimed:

```sh
contextq item update refactor internal/cli/root.go DONE
contextq item update refactor internal/cli/root.go FAILED
contextq item update refactor internal/cli/root.go CANCELED
```

Inspect all lifecycle events for a key:

```sh
contextq item history refactor internal/cli/root.go
```

## Recommended Agent Loop

1. Run `contextq queue list` to find the relevant queue.
2. Run `contextq queue read <queue>` and follow its context.
3. Run `contextq item list <queue> --state AVAILABLE` only to inspect rough backlog.
4. Run `contextq queue read <queue>` again immediately before claiming.
5. Run `contextq item pop <queue>` to atomically claim work.
6. Do the work for the returned key.
7. Run `contextq item update <queue> <key> DONE` when complete.
8. If blocked or unsuccessful, update the key to `FAILED` or `CANCELED` and leave useful notes in your final message or external task system.

## State Semantics

- `AVAILABLE`: work can be claimed.
- `CLAIMED`: work is owned by an agent.
- `DONE`: work completed successfully.
- `FAILED`: work was attempted but did not succeed.
- `CANCELED`: work was intentionally abandoned or invalidated.

Terminal states are `DONE`, `FAILED`, and `CANCELED`. To retry a terminal key, push the same key again; this creates a fresh lifecycle at the back of the queue.

## Error Handling

Expected failures are part of normal coordination:

- `duplicate_available_key`: another available lifecycle already exists for that key.
- `no_available_items`: there is currently nothing to claim.
- `queue_name_ambiguous`: use the queue UUID instead of the name.
- `invalid_state_transition`: update from the current lifecycle state is not allowed.
- `no_active_lifecycle`: the key has no non-terminal lifecycle to update.

When automating, run with `--json` and branch on the `code` field.
