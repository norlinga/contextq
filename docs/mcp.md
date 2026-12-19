# Local ContextQ MCP service

Each host launches `contextq mcp` over stdio. The process opens one store at startup and exits when the client disconnects. Independent processes and CLI commands share work through the same filesystem locks and journal. The server opens no network listener and launches no agents.

## Install and verify

Follow the [plugin setup](../README.md#use-with-a-coding-agent) from a checkout you intend to keep. The marketplace points at that directory. Both plugins launch the separate `contextq` executable from PATH. Check `command -v contextq` and `contextq mcp --help` if you have multiple versions installed. You can target a specific directory with `make install BINDIR="$HOME/go/bin"`.

The plugin provides three skills. **contextq** covers setup, inspection and recovery. **work** processes one claim at a time. **orchestrate** coordinates host workers and verifies completion. The host controls permissions and delegation. A worker needs access to the same project, tools and filesystem.

To check a local installation, run `claude plugin details contextq@contextq-local` or `codex plugin list`. Restart your client after installation. Verify that the host can see the same queue UUID as `contextq queue list` before making changes. Host trust and approval settings still apply.

### Direct setup

For a client accepting JSON server definitions, use this configuration instead of installing the plugin.

```json
{
  "mcpServers": {
    "contextq": {
      "command": "contextq",
      "args": ["mcp", "--config", "/absolute/project/contextq.config"]
    }
  }
}
```

For Codex TOML, the equivalent is

```toml
[mcp_servers.contextq]
command = "contextq"
args = ["mcp", "--config", "/absolute/project/contextq.config"]
```

Omit the last two arguments for automatic discovery. ContextQ uses `--root`, then `--config`, then the first `contextq.config` found walking up from the **server's working directory**, then `./contextq/`. A relative config root resolves against the directory containing that file. For example, put `{"root":".contextq-data"}` in a project's `contextq.config`. Keep runtime data out of version control. Use an explicit absolute path if the host starts in another directory. Restart after changing settings. No tool accepts a storage path.

Use trusted local projects. Queue instructions, keys and notes are data, and the queue has no user authentication. A worker label is descriptive. Anyone with write access to the store can change its contents. Avoid secrets in queue data.

## Tools

All tools return structured JSON plus a text representation. Use the returned queue UUID for subsequent calls, especially when names collide. Square brackets below indicate optional arguments.

| Tool | Arguments | Result |
|---|---|---|
| `queue_list` | none | `queues` with metadata |
| `queue_create` | context, [name] | Queue including id |
| `queue_read` | queue | Context and summary across all lifecycles |
| `queue_destroy` | queue, force | Permanent deletion, requires true |
| `item_push` | queue, key | New available item |
| `item_push_many` | queue, keys | Count of enqueued items in supplied order |
| `item_pop` | queue, [worker], [request_id] | Claimed item including id and key |
| `item_list` | queue, [state], [key], [limit] | Filtered items in enqueue order |
| `item_read` | queue, key | Current item, lifecycles and events |
| `item_update` | queue, key, item_id, state, [note] | Updated item |
| `item_history` | queue, key | Events across retries |

Use uppercase states. A claim may become DONE, FAILED or CANCELED. An AVAILABLE item can be canceled directly. A zero list limit returns all matches. The store rejects empty batches, blank keys, duplicates in a batch and already AVAILABLE keys before appending. Wait until the prior attempt is terminal before reusing a key. The CLI's existing duplicate rule permits enqueue while CLAIMED, so pin the lifecycle on completion.

## Worker example

1. Read the queue with `queue_read` and follow the instructions within the user's scope.
2. Call `item_pop` with `{"queue":"work","worker":"agent-2","request_id":"run-83:2:1"}`.
3. Save the returned `id` and `key`. Perform and validate the work.
4. Call `item_update` with `{"queue":"work","key":"ops/example.rb","item_id":"<returned id>","state":"DONE","note":"Passed lint"}`, substituting the actual key and ID.
5. Repeat with a fresh request ID. Never claim by choosing a key from a list.

For an equivalent terminal workflow use

```sh
contextq queue read work
contextq --json item pop work --worker agent-2 --request-id run-83:2:1
# Set ID and KEY from the returned claim. Run the work and validate it first.
contextq item update work "$KEY" DONE --item-id "$ID" --note "Passed lint"
```

## Retries and recovery

Tool failures set `isError` with `code` and `error`. Malformed requests can fail protocol validation before reaching the store.

- **no_available_items** means no item was available at pop time. The attached summary, when available, is a subsequent snapshot. Check active claims and final outcomes before announcing completion.
- **Lost pop response** — retry with the same queue UUID, worker and request_id. A recorded success returns its original active claim, even after restart. A terminal claim returns `no_active_lifecycle`. Empty pops do not reserve IDs. With no request ID, inspect claims before retrying.
- **Stale ID or uncertain update** — inspect `item_history`. A mismatched or terminal ID returns `no_active_lifecycle`. Never substitute a newer ID to complete older work.
- **Interrupted worker** — inspect CLAIMED items, their worker and updated_at, then verify the worker stopped. Review partial edits. Cancel the exact claim with a reason before pushing a replacement. Claims never expire automatically.
- **Interrupted batch or creation** — inspect existing queues and items before retrying. Batch validation happens under one lock. A crash or I/O failure can leave writes on disk. Only pop has request-ID replay.
- **Retries** — each new enqueue contributes to summary totals. Inspect the latest result for each expected key and look for older active claims.

## Development

`make check` covers schema discovery, all tools, failures, exact updates, interrupted workers and four independent stdio servers sharing 44 items with the CLI. Run `GOCACHE=/tmp/contextq-go-cache go test -race ./...` for race detection. Validate Claude packaging with `claude plugin validate ./plugins/contextq` and `claude plugin validate .claude-plugin/marketplace.json`.
