# Work with a queue from the terminal

[Install ContextQ](../README.md#install-contextq) first. You can run these commands while agents use the [MCP plugin](mcp.md). Each process must use the same storage directory.

## Complete a task

Run these steps in the same shell. The example uses a temporary project and a real file.

```sh
demo=$(mktemp -d) && cd "$demo" || exit 1
printf '%s\n' '{"root":".contextq-data"}' > contextq.config
printf '%s\n' 'red green blue' > colors.txt
queue=$(contextq queue create "Count the words in the file and record the count." --name counts)
contextq item push "$queue" colors.txt
contextq queue read "$queue"
```

The instructions belong to the queue. They apply to every item. The command saves the queue ID in `queue`. A name also works if it identifies one queue.

Claim one task. Save the response so you can finish that exact attempt.

```sh
claim=$(contextq item pop "$queue" --worker alice --request-id demo-1)
printf '%s\n' "$claim"
```

The output has three fields separated by tabs. Check that it shows an ID, `CLAIMED`, and `colors.txt` before continuing. Running `pop` again with a new request ID could claim another task.

```sh
id=$(printf '%s\n' "$claim" | cut -f1)
key=$(printf '%s\n' "$claim" | cut -f3)
wc -w < "$key"
```

The count should be 3. Record the result and check the history.

```sh
contextq item update "$queue" "$key" DONE --item-id "$id" --note "3 words"
contextq --json item history "$queue" "$key"
contextq queue read "$queue"
```

The history shows who claimed the task and the note they left. The summary should show one completed item. The queue remains on disk after the shell closes. Run `pwd` to see the directory you can return to.

## Check progress in an existing project

Run `contextq queue list` in the project. Copy the queue ID into `queue`. For example, use `queue=counts` if the name is unique.

| What do you need to know? | Command |
|---|---|
| What are the instructions and totals? | `contextq queue read "$queue"` |
| What can workers claim? | `contextq item list "$queue" --state AVAILABLE` |
| Who is working on what? | `contextq --json item list "$queue" --state CLAIMED` |
| What failed and why? | `contextq --json item list "$queue" --state FAILED` |
| What happened to one file? | `contextq --json item read "$queue" colors.txt` |

A worker label and an outcome note appear only if the worker supplied them. Listing items never claims them.

**Count attempts separately from files.** If a file fails once and passes on retry, the summary includes one `FAILED` and one `DONE`. Check the latest result for each expected key and look for unfinished claims before reporting success.

## Recover interrupted work

If a worker loses the response to `pop`, repeat the call with the same queue ID, worker label, and request ID. A successful claim survives a restart. If the item has already reached a final state, the retry returns `no_active_lifecycle`. Use a new request ID for each new task.

If a worker stops, its claim stays active. Claims have no timeout.

1. Confirm that the worker stopped. Check for partial changes before assigning the work again.
2. Run `contextq --json item list "$queue" --state CLAIMED`. Set `key` and `id` to the exact values from the abandoned claim.
3. Cancel that attempt and inspect all attempts for the key.

```sh
contextq item update "$queue" "$key" CANCELED --item-id "$id" --note "Worker stopped"
contextq --json item list "$queue" --key "$key"
```

If no attempt for the key is `AVAILABLE` or `CLAIMED` and work remains, run `contextq item push "$queue" "$key"`. The new attempt goes to the back of the queue. You can use the same push command after a failure. The old history stays intact.

## Use scripts

Pass `--json` to get JSON on standard output. On failure, check the exit status and read the JSON error from standard error. Branch on `code`. See the [error reference](v1-spec.md#error-codes).

## Remove a queue

Keep the queue if you need its history. When all workers have stopped and you want to delete the queue permanently, check its ID with `contextq queue list`. Run `contextq queue destroy <queue-id> -f` with that ID. This removes the queue and journal without another prompt. It leaves the project files alone.
