# Content review (Conductor client)

Product design: [hyperme-sh/docs `design/aiuditor-content-review.md`](https://github.com/hyperme-sh/docs/blob/main/design/aiuditor-content-review.md).

AIuditor service behavior: [hyperme-sh/aiuditor `docs/features/content-review.md`](https://github.com/hyperme-sh/aiuditor/blob/main/docs/features/content-review.md) (lands with content-review rollout).

## Production HTTP client

Configured `aiuditor.mode: "http"` uses `internal/aiuditor/ProductionHTTP`. The client:

- Decodes optional verdict `flags` (`flag_id`, `category`, `severity`, `explanation`), and optional `enterprise_outcome` / `ticket_id` ([aiuditor#176](https://github.com/hyperme-sh/aiuditor/pull/176)), while still rejecting other unknown JSON fields. `category`, `explanation`, and `ticket_id` lengths are checked in Unicode characters to match AIuditor. Enterprise fields are validated and ignored for harness forwarding until a harness contract exists; Conductor does **not** send `enterprise_context` on review requests.
- Uses a default **6s** review timeout (`aiuditor.timeout_seconds`), strictly longer than AIuditor's default **4s** model-review deadline. Config load rejects `timeout_seconds` at or below that deadline. If operators raise AIuditor's review deadline (up to **30s**), they must raise Conductor's `timeout_seconds` by the same margin so the client does not cancel first.
- Sends a stable `request_id` per canonical request-body generation for **logging and correlation** on both sides. AIuditor's content-review cache is keyed by content and context (tenant, user, protocol, canonical body, locality, versions), not by `request_id`. Conductor still rotates `request_id` when the body changes (modify, compaction, notes) so operators can correlate each generation; repeated reviews of the same body within one proxied call reuse the same id while AIuditor re-runs route and access policy.
- Forwards merged flags to the user-facing harness on `X-Conductor-AIuditor-Flags` as a JSON array. The harness decides whether to continue, block, or ask for approval; Conductor does not block on flags alone.

When AIuditor has content review **off**, responses omit `flags` and behavior matches the pre-rollout contract.

## Related docs

- [Production model review](../production-model-review.md)
- [AIuditor hop](../aiuditor.md)