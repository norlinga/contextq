# Develop ContextQ

Use Go 1.25 or later and Make. Install the Trellis CLI to run the full checks.

| Task | Command |
|---|---|
| Build `bin/contextq` | `make build` |
| Run directly from source | `go run ./cmd/contextq --help` |
| Install in `~/.local/bin` | `make install` |
| Install in another directory | `make install BINDIR="$HOME/go/bin"` |
| Run Go tests | `make test` |
| Check Go code | `make vet` |
| Check source contracts | `make trellis-lint` |
| Run all three checks | `make check` |
| Check for data races | `GOCACHE=/tmp/contextq-go-cache go test -race ./...` |

## Where to make changes

| Path | Purpose |
|---|---|
| `cmd/contextq/` | Executable entry point |
| `internal/cli/` | Commands, config discovery and terminal output |
| `internal/mcpserver/` | Tool definitions, schemas and responses |
| `internal/domain/` | Queue types, events and state changes |
| `internal/store/` | Shared storage interface and error codes |
| `internal/fsstore/` | Journal, file locks and recovery of state from events |
| `plugins/contextq/` | Shared skills, host manifests and MCP launch settings |
| `.agents/plugins/marketplace.json`, `.claude-plugin/marketplace.json`, and `.cursor-plugin/marketplace.json` | Local plugin catalogs |

Read and update the paired `.trellis` contract before changing a source file. Add new source contracts to `TRELLIS_SIDECARS` in the Makefile. Keep build output, local queues, private agent settings and personal config files out of Git.

## Check the integration

Run `make check` before submitting changes. The tests in [internal/cli/mcp_test.go](../internal/cli/mcp_test.go) start independent server processes. They exercise the tool schemas, claim recovery, and four workers sharing a 44-item queue with the CLI.

For plugin changes, run `claude plugin validate ./plugins/contextq` and `claude plugin validate .claude-plugin/marketplace.json`. Check both hosts with the [two-file example](../README.md#try-the-plugin-on-two-files). Use the updated executable on your host's PATH and check the installed plugin version. Hosts can cache installed files.
