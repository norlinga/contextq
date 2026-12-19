# Use ContextQ with a coding agent

The **MCP server** lets an agent read queues, claim tasks, and report results. The **plugin** registers that server with Claude Code or Codex and gives the agent three skills. The coding tool decides which actions to approve and when to start workers.

[Install the plugin and try two files](../README.md#install-the-plugin) if you use Claude Code or Codex. For a different client or an explicit storage path, [configure MCP directly](#connect-an-mcp-client). Choose one setup per client to avoid duplicate tools.

**Upgrading an existing installation?** Stop all MCP servers and CLI workers that share the storage root before switching binaries. Older releases lock a file inside each queue. The new release uses a separate `locks/` directory, so old and new processes cannot coordinate safely. Upgrade every worker, then restart the clients. Existing queues need no conversion.

## What to ask your agent

| Skill | Example request |
|---|---|
| [contextq](../plugins/contextq/skills/contextq/SKILL.md) | “Show me which tasks in the tests queue failed. Check whether any passed on a later attempt.” |
| [work](../plugins/contextq/skills/work/SKILL.md) | “Work through the tests queue one file at a time. Record the checks you ran.” |
| [orchestrate](../plugins/contextq/skills/orchestrate/SKILL.md) | “Use three workers to process the tests queue. Check the final diff and run the full test suite.” |

For a new queue, tell the agent how to divide the work, which files it can change, and how to check each result. Give shared files to a single worker. Each worker needs access to the tools and the same queue directory.

## Connect an MCP client

[Install the executable](../README.md#install-contextq). Choose a local server that uses standard input and output (stdio). Set the command to `contextq` and the first argument to `mcp`. The client starts and stops the process. You do not need to run a separate service or open a port.

The examples below select one project. Replace `/absolute/project/contextq.config` with the full path to an existing [project config](../README.md#use-it-in-your-project). For automatic discovery, remove both `--config` and the path from the argument list.

### JSON client configuration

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

### Codex TOML configuration

```toml
[mcp_servers.contextq]
command = "contextq"
args = ["mcp", "--config", "/absolute/project/contextq.config"]
```

Restart the client. Ask it to call `queue_list`. Compare the queue IDs with `contextq queue list` in the project. A direct connection supplies the tools. The plugin also supplies the skills.

## Troubleshooting

| Symptom | What to check |
|---|---|
| The host cannot find `contextq` | Run `command -v contextq`. Check the host's PATH or use the full executable path in a direct connection. |
| The executable has no `mcp` command | Run `contextq mcp --help`. An older copy may come first on PATH. Rebuild from the checkout and restart the host. |
| The server waits when you run `contextq mcp` | It expects protocol messages from a client. Press Ctrl+C and let the client start it. |
| No tools appear | Check the plugin list, project trust, and host permissions. Restart the session. Claude Code can show the plugin inventory with `claude plugin details contextq@contextq-local`. |
| Windows reports access denied during a write | Check that the host runs the updated executable and can write to the storage root. Older builds could report a directory sync error after writing data. Inspect the queue before retrying. |
| The agent sees a different queue list | Check where the host starts the server. Use an explicit config path if the server starts outside the project. Restart after any config change. |
| No work is available but the queue has unfinished items | Inspect `item_list` with `state` set to `CLAIMED`. Follow the [recovery steps](cli.md#recover-interrupted-work) if a worker stopped. |

Each server selects its storage directory once at startup. It uses the first match in this list.

1. `--root <directory>`
2. `--config <file>`
3. The nearest `contextq.config` in the server's working directory or a parent directory
4. `./contextq/` in the server's working directory

A relative `root` in a config file starts from the directory containing that file. A relative `--root` starts from the working directory. Tool calls cannot switch directories.

**Privacy and access.** The journal stays on disk. Your coding tool can send tool results to its model. Keep secrets out of queue instructions, keys and notes. Local file permissions control access. Worker labels help you identify claims. They do not authenticate workers.

## Tool reference

Tools return structured JSON and text. Use the queue UUID as `queue` to avoid ambiguity. Brackets indicate optional arguments.

| Tool | Arguments | Result |
|---|---|---|
| `queue_list` | None | Queues with IDs and instructions |
| `queue_create` | context, [name] | New queue with its ID |
| `queue_read` | queue | Instructions and counts for all attempts |
| `queue_destroy` | queue, force | Deletes the queue and journal when `force` is true |
| `item_push` | queue, key | New available item |
| `item_push_many` | queue, keys | Number of items added in the supplied order |
| `item_pop` | queue, [worker], [request_id] | Claimed item with `id` and `key` |
| `item_list` | queue, [state], [key], [limit] | Matching attempts in queue order. Zero means no limit. |
| `item_read` | queue, key | Latest attempt, all attempts and events |
| `item_update` | queue, key, item_id, state, [note] | Updated item |
| `item_history` | queue, key | Events for all attempts |

### Enqueue work safely

An `AVAILABLE` attempt blocks another push of the same key. A `CLAIMED` attempt allows another push, so two workers could end up processing the same file. For a retry, wait until the earlier attempt finishes or explicitly cancel it by ID after confirming the worker has stopped.

The CLI and MCP tools count UTF-8 bytes before JSON escaping. A multibyte character can use several bytes.

| Input | Maximum bytes |
|---|---:|
| New key in `item_push` or each entry in `item_push_many` | 8,192 |
| `worker` in `item_pop` | 1,024 |
| `request_id` in `item_pop` | 1,024 |
| `note` in `item_update` | 2,048 |

An oversized key rejects the entire batch before any item is added. You can still claim and finish older items with longer keys. Keep detailed output in a file and put its path in the note.

### Claim and complete one item

Read `queue_read` before each claim. Call `item_pop` with a fresh request ID.

```json
{"queue":"counts","worker":"alice","request_id":"run-83:alice:1"}
```

Use the returned `key` to select the file. Copy the returned **item** `id` into `item_id`. For example, if Alice receives `colors.txt` and counts three words, her `item_update` arguments could be

```json
{
  "queue": "counts",
  "key": "colors.txt",
  "item_id": "d5ce2a29-f818-4af4-a9ef-5bb7ab7f01c9",
  "state": "DONE",
  "note": "3 words"
}
```

Use `FAILED` if the work fails or `CANCELED` if you intentionally stop it. Include the reason in `note`.

### Handle a lost response

Canceling a request stops it from waiting for a queue lock. A write that already started may have completed. If you missed the response, check what happened before issuing another mutation.

- **Pop** — Repeat the same queue ID, worker and request ID. A recorded claim returns the same item while active. After completion it returns `no_active_lifecycle`. Without a request ID, inspect outstanding claims before trying again.
- **Update** — Check `item_history` for the original item ID. A later attempt for the same file has a different ID.
- **Create or push** — Check the queue or item list before retrying. Only `item_pop` supports replay by request ID.

Tool failures set `isError` and include `code` and `error`. The [error table](v1-spec.md#error-codes) lists expected codes. Invalid arguments can fail schema validation before the tool runs. On `no_available_items`, the server also tries to return a fresh summary. Other workers can change the counts between the pop and the summary.
