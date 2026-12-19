# contextq

**`contextq` is an agent-native local job queue for multiple agents working in one project. The CLI and local MCP server share the same append-only event journal.**

It provides named queues with required agent-facing context, FIFO work distribution over string keys, and durable event history using an inspectable local filesystem backend.

The v1 behavior is specified in [docs/v1-spec.md](docs/v1-spec.md). This repository is Trellis-aware: source files have `.trellis` sidecars that define their contracts.

`contextq` is especially suited to agentic workflows. CLI-only agents can reference the [contextq agent skill](AGENT_SKILL.md) so they know how to create and read queues, claim work safely, update item state, and coordinate with other agents.

## Use with a coding agent

Build from this checkout with Go 1.25 or newer. Install in a directory on your agent’s PATH.

```sh
make install
contextq mcp --help
```

Install the plugin from the repository root for your preferred host.

**Claude Code**

```sh
claude plugin marketplace add "$PWD"
claude plugin install contextq@contextq-local
```

**Codex**

```sh
codex plugin marketplace add "$PWD"
codex plugin add contextq@contextq-local
```

Start a new session in the target project. Try asking the agent to “Use ContextQ to list the queues in this project and summarize outstanding claims.” The plugin includes queue management, worker and orchestration skills. Other MCP clients can launch `contextq mcp` directly.

See [local MCP setup and tool reference](docs/mcp.md) for project selection, recovery, and verification.

## Status

Implemented:

- Local stdio MCP server with 11 typed tools and Claude Code and Codex plugins
- Batch enqueue, worker labels, replay of successful pop requests, exact updates and outcome notes
- Queue commands: `list`, `create`, `read`, `destroy -f`
- Item commands: `push`, `pop`, `list`, `read`, `update`, `history`
- Default filesystem storage under `./contextq/`
- Configurable filesystem storage through `--root`, `--config`, `contextq.config`, upward directory search, then defaults
- Human-readable output by default and `--json` for data and errors
- Stable JSON error codes for expected failures

Deferred beyond v1:

- Different storage backends
- Automatic claim expiry and renewal
- Remote or daemon mode

## Install

Build the CLI:

```sh
make build
```

Install to `~/.local/bin`:

```sh
make install
```

Install to a custom directory:

```sh
make install BINDIR=/usr/local/bin
```

Or run directly from source:

```sh
go run ./cmd/contextq --help
```

## Usage

Create a queue:

```sh
contextq queue create "Work on files with care" --name work
```

Push and claim work:

```sh
contextq item push work pkg/foo.go
contextq item pop work
```

Complete or fail the claimed key:

```sh
contextq item update work pkg/foo.go DONE
contextq item history work pkg/foo.go
```

Use JSON output:

```sh
contextq --json queue read work
```

JSON errors include both `code` and `error`:

```json
{
  "code": "queue_not_found",
  "error": "queue not found"
}
```

Use a config file:

```json
{
  "root": ".contextq-data"
}
```

Then run:

```sh
contextq --config contextq.config queue list
```

Override the filesystem storage root directly:

```sh
contextq --root .contextq-data queue list
```

## Repository Layout

- `cmd/contextq/`: CLI entry point
- `internal/cli/`: Cobra command wiring, config discovery, and output formatting
- `internal/mcpserver/`: typed MCP tools bound to one store
- `plugins/contextq/`: Claude Code and Codex manifests, MCP launch configuration and skills
- `internal/domain/`: queue and item domain types
- `internal/store/`: storage interface and shared storage errors
- `internal/fsstore/`: local filesystem backend
- `docs/v1-spec.md`: public v1 behavior specification

## Development

Run the full validation suite:

```sh
make check
```

Build the CLI:

```sh
make build
```

Install the CLI to `~/.local/bin`:

```sh
make install
```

Install to a custom directory:

```sh
make install BINDIR=/usr/local/bin
```

Run tests directly:

```sh
GOCACHE=/tmp/contextq-go-cache go test ./...
```

Run vet:

```sh
GOCACHE=/tmp/contextq-go-cache go vet ./...
```

Run Trellis lint:

```sh
make trellis-lint
```

When changing source files, read and update the paired `.trellis` sidecar first. Run `make check` before sending changes for review.

## What Gets Tracked

Tracked:

- Go module files: `go.mod`, `go.sum`
- Source, tests, and Trellis sidecars
- `Makefile`
- `README.md`
- `LICENSE`
- `AGENT_SKILL.md`
- Public docs such as `docs/v1-spec.md`

Not tracked:

- Built binaries under `bin/`
- Local runtime data such as `contextq/` or `.contextq-data/`
- Personal agent instructions such as `AGENTS.md`, `CLAUDE.md`, and private files under `.agents/` (the plugin catalog is tracked)
- Working notes such as `docs/trellis-observations.md`

## Maintainer

Maintained by [@norlinga](https://github.com/norlinga).

## License

MIT License. See [LICENSE](LICENSE).
