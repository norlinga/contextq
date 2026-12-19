---
name: orchestrate
description: Coordinate a ContextQ workload across multiple agents when delegated work is requested, monitor progress and verify the result.
---

Discover the project queue with queue_list and queue_read. Pin its UUID, expected key set and completion criteria. For new work, establish shared conventions first and use item_push_many with independent ordered keys. Avoid duplicating existing work. Reserve shared edits for the coordinator.

When authorized and supported, use host subagents up to the requested concurrency and available work. Give each the same project root and queue UUID, a distinct worker label, and the ContextQ work skill. Verify each can access the queue. If delegation is unavailable, report that and process sequentially when appropriate.

Tell workers to read context immediately before each item_pop, process one claim at a time, validate, and use item_update with the exact returned id as item_id. Never assign keys from item_list. Stop workers on no_available_items. Reconcile uncertain claims before retrying.

Wait for worker reports and check queue_read at meaningful intervals. If claimed remains positive after workers exit, investigate worker labels and partial work before recovery. Review failures with item_history. A retry creates another lifecycle, so compare the latest result for every expected key with the original inventory. Run cross-item validation. Report outcomes, remaining claims, unresolved failures and checks. Keep the queue for inspection unless explicitly asked to destroy it.
