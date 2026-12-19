---
name: work
description: Process a ContextQ queue as an individual worker, claiming one item at a time and recording exact outcomes.
---

Use the assigned queue UUID and a stable worker label. Do not spawn more workers. Use ContextQ MCP tools in this loop.

1. Call queue_read immediately before each claim. Follow its shared instructions within user and repository constraints.
2. Call item_pop with queue, worker and a fresh request_id unique to this claim (for example a session UUID plus sequence number). Only a successful pop assigns work. Save the returned key and id. On no_available_items, stop and report your results, including any outstanding claims. On a lost response, retry with the same worker and request_id. A terminal claim returns no_active_lifecycle. Without a request_id, inspect item_list filtered by CLAIMED and reconcile your label before any further pop. Stop if ownership is unclear.
3. Work only on the assigned key. Validate the result. Avoid unrelated edits and flag shared-file conflicts to the coordinator.
4. Call item_update with queue, key, item_id set to the returned id, and state DONE after validation, FAILED for unsuccessful work or CANCELED for intentional abandonment. Give a concise note for exceptions. If the outcome is uncertain, inspect item_history before continuing. Never complete a different attempt for the same key.
5. Repeat while authorized. Report completed keys, failures, validation and remaining concerns. Never requeue failures in an unbounded loop.
