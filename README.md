# ContextQ

ContextQ gives coding agents on one machine a shared list of work. Each worker claims the next available task, does the work, and records the result. You can check progress from a terminal, even after an agent session ends.

**New MCP server and plugin** — [Claude Code and Codex](#install-the-plugin) can now create queues, claim tasks, and report results directly. The plugin includes three skills for managing queues, doing the work, and coordinating workers. [Other clients](docs/mcp.md#connect-an-mcp-client) can connect through the Model Context Protocol (MCP).

## When to use ContextQ

You have 44 files that need tests and four agents. If you assign 11 files to each agent, one worker may get most of the difficult files.

Put all 44 paths in one queue and write the test requirements once. Each agent takes the next file as soon as it finishes the last one. Two agents that ask at the same time get different items. You can see which files failed and retry just those files.

Use ContextQ for independent tasks on one machine. Your coding tool starts the agents. ContextQ reserves items, but it does not lock files. If two tasks change the same code, run them in order.

## Install ContextQ

Use a Unix shell with Go 1.25 or later and Make. Open the top directory of the [ContextQ source code](https://github.com/norlinga/contextq) that contains the Makefile and the `plugins/` directory. If you have an older CLI, rebuild it to get MCP support.

```sh
make install
export PATH="$HOME/.local/bin:$PATH"
contextq mcp --help
```

You should see help for the MCP server. The command above sets `PATH` for the current shell. Make sure your coding tool can also find `contextq` when it starts.

[Install the plugin](#install-the-plugin) for Claude Code or Codex, [connect another MCP client](docs/mcp.md#connect-an-mcp-client), or [use the terminal alone](#try-the-cli-without-an-agent).

## Install the plugin

Run the commands for your coding tool from the **ContextQ checkout**. Keep this directory in place. The local plugin catalog points to it. The plugin uses the executable you installed above.

### Claude Code

```sh
claude plugin marketplace add "$PWD"
claude plugin install contextq@contextq-local
claude plugin details contextq@contextq-local
```

### Codex

```sh
codex plugin marketplace add "$PWD"
codex plugin add contextq@contextq-local
codex plugin list
```

Look for `contextq@contextq-local`. Start a new session for the plugin to take effect. Your coding tool controls project trust, tool permissions, and whether it can start other agents.

## Try the plugin on two files

Run this example in a temporary directory so you can see what changes before you use ContextQ in a project.

```sh
demo=$(mktemp -d) && cd "$demo" || exit 1
printf '%s\n' '{"root":".contextq-data"}' > contextq.config
printf '%s\n' 'red green blue' > colors.txt
printf '%s\n' 'cat dog' > animals.txt
contextq queue create "Count the words in the claimed file. Record the count in the outcome note. Leave the file unchanged." --name counts
contextq item push counts colors.txt
contextq item push counts animals.txt
contextq queue read counts
```

The queue should show `available: 2`. Start Claude Code or Codex **in this temporary directory** with `claude` or `codex`. Give it this request.

> Use the ContextQ plugin to process the counts queue. Read the instructions, claim one file at a time, and record each result. Show me the counts when you finish.

After the session, check the results in the same directory.

```sh
contextq queue read counts
contextq --json item list counts
```

Expect `done: 2`, `available: 0`, and `claimed: 0`. Look for a `note` on each item. The count should be 3 for `colors.txt` and 2 for `animals.txt`. If the agent cannot see the queue, [check its working directory](docs/mcp.md#troubleshooting).

## Try the CLI without an agent

This example runs in a separate temporary directory. It simulates two workers asking for work before either finishes. Each line from `pop` shows the item ID, state, and key. A **key** is the name you give a task, such as a file path.

```sh
(
  demo=$(mktemp -d) && cd "$demo" || exit 1
  printf '%s\n' '{"root":".contextq-data"}' > contextq.config
  contextq queue create "Check that each file has a title." --name titles
  contextq item push titles intro.md
  contextq item push titles setup.md
  contextq item pop titles --worker alice
  contextq item pop titles --worker bob
  contextq queue read titles
)
```

Alice gets `intro.md`. Bob gets `setup.md`. The queue shows `available: 0` and `claimed: 2`. **An empty list of available tasks does not mean the work is complete.** Both workers still need to report a result. See the [CLI walkthrough](docs/cli.md) to complete a task and inspect its history.

## Use it in your project

Start in the project you want to work on. If it has a `contextq.config` file, check it first. Otherwise, create one in the project root so workers in subdirectories find the same queue.

```json
{"root": ".contextq-data"}
```

Add `.contextq-data/` to the project's `.gitignore`. Without a config or an explicit storage path, ContextQ uses `./contextq/` in the directory where it starts. The local server needs no database, account, or listening port.

For a project with documentation under `docs/`, try this request.

> Use ContextQ to check the Markdown files in docs/ for broken relative links. Create a queue with one key per file. Use two workers. Have each worker record broken links in its note. Leave the files unchanged. Report any failed checks and any files still claimed.

## Guides

- [CLI walkthrough and recovery](docs/cli.md) covers status, retries, and interrupted workers.
- [MCP and plugin guide](docs/mcp.md) covers the three skills, 11 tools, and client setup.
- [Agent instructions](AGENT_SKILL.md) cover workers that use shell commands.
- [Behavior specification](docs/v1-spec.md) defines the queue rules and storage format.
- [Development guide](docs/development.md) covers builds, tests, and repository layout.

[Website](https://contextq.longship.dev) · [GitHub](https://github.com/norlinga/contextq) · [Maintainer](https://github.com/norlinga) · [MIT license](LICENSE)
