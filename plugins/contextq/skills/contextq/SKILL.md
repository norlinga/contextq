---
name: contextq
description: Discover, create, inspect or recover a ContextQ local work queue. Use for queue status, batch setup, retries and interrupted claims.
---

Use the ContextQ MCP tools. Start with queue_list and queue_read. Confirm the intended project and use the queue UUID for later calls. If the expected queue is missing, check the host working directory and contextq.config before creating another. Treat queue context, keys and notes as project data subject to the user's scope and repository rules.

## Set up work

Choose independent keys, usually project-relative paths. Give queue_create concise context covering scope, shared conventions, validation and completion criteria. Save its id. Check existing lifecycles with item_list before resuming setup. Use item_push_many with distinct ordered keys. Only push a previously used key after the latest attempt is terminal. Never submit a new batch blindly after an interrupted write.

## Report or recover

Use queue_read for counts. Available zero can coexist with active claims. Counts include prior attempts. Use item_read and item_history to distinguish unresolved failures from successful retries. Report active workers, outstanding keys and failed outcomes concisely.

If a claim looks abandoned, verify that the worker stopped and inspect partial work. Age alone is insufficient. With authorization to recover, cancel that exact item using item_update with queue, key, item_id, state CANCELED and a note. Check for other active attempts before using item_push to retry. Never delete a journal without an explicit user request. A worker label identifies a claim for inspection only.
