# contextq

**`contextq` is an agent-native local job queue exposed as a CLI, backed by a per-queue append-only event journal — the minimal viable coordination primitive for multiple AI agents sharing work on the same body of code.**

It provides named queues with required agent-facing context, FIFO work distribution over string keys, and durable event history using an inspectable local filesystem backend.

The v1 behavior is specified in [docs/v1-spec.md](docs/v1-spec.md). This repository is Trellis-aware: source files have `.trellis` sidecars that define their contracts.

`contextq` is especially suited to agentic workflows. Agents working in a project should install or reference the canonical [contextq agent skill](AGENT_SKILL.md) so they know how to create and read queues, claim work safely, update item state, and coordinate with other agents.

## Status

Implemented:

- Queue commands: `list`, `create`, `read`, `destroy -f`
- Item commands: `push`, `pop`, `list`, `read`, `update`, `history`
- Default filesystem storage under `./contextq/`
- Configurable filesystem storage through `--root`, `--config`, `contextq.config`, upward directory search, then defaults
- Human-readable output by default and `--json` for data and errors
- Stable JSON error codes for expected failures

Deferred beyond v1:

- Different storage backends
- Advanced `item_id` operations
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
contextq item pop work
contextq item push work pkg/foo.go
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
- Personal agent instructions such as `AGENTS.md`, `CLAUDE.md`, and `.agents/`
- Working notes such as `docs/trellis-observations.md`

## Maintainer

Maintained by [@norlinga](https://github.com/norlinga).

## License

MIT License. See [LICENSE](LICENSE).
