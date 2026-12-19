# Changelog

## v0.3.0

ContextQ now serves local queues over MCP. Claude Code and Codex plugins include skills for setting up queues, coordinating workers and claiming tasks.

### Upgrading

Stop all CLI workers and MCP servers sharing a storage root before upgrading. Older versions use a different lock location. Upgrade every worker together, then restart clients. Existing queues need no conversion.

### Changes

- Enqueue batches over MCP, retry interrupted claims with a request ID, and report outcomes by item ID with a note.
- Check the executable with `contextq --version`. CLI and MCP report the same version.
- Prevent pending writes from recreating deleted queues and let canceled requests stop waiting for locks.
- Avoid directory flush failures on Windows and preserve file flushes.
- Reserve journal space for claim and outcome metadata. New keys are limited to 8,192 UTF-8 bytes. Existing longer keys can still be completed.
- Split the filesystem store by responsibility and add benchmarks for replay, listing and claiming.

### Install

Download a [release archive](https://github.com/norlinga/contextq/releases/tag/v0.3.0) or run the following command with Go 1.25 or later.

```sh
go install github.com/norlinga/contextq/cmd/contextq@v0.3.0
```

See the [plugin instructions](https://github.com/norlinga/contextq/blob/v0.3.0/README.md#install-the-plugin) and [MCP guide](https://github.com/norlinga/contextq/blob/v0.3.0/docs/mcp.md).
