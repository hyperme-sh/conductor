# Content review (Conductor client)

Product design: [hyperme-sh/docs `design/aiuditor-content-review.md`](https://github.com/hyperme-sh/docs/blob/main/design/aiuditor-content-review.md).

AIuditor service behavior: [hyperme-sh/aiuditor `docs/features/content-review.md`](https://github.com/hyperme-sh/aiuditor/blob/main/docs/features/content-review.md) (lands with content-review rollout).

## Production HTTP client

Configured `aiuditor.mode: "http"` uses `internal/aiuditor/ProductionHTTP`. The client:

- Decodes optional verdict `flags` (`flag_id`, `category`, `severity`, `explanation`), and optional `enterprise_outcome` / `ticket_id` ([aiuditor#176](https://github.com/hyperme-sh/aiuditor/pull/176)), while still rejecting other unknown JSON fields. Enterprise fields are validated and ignored for harness forwarding until a harness contract exists; Conductor does **not** send `enterprise_context` on review requests.
- Uses a default **6s** review timeout (`aiuditor.timeout_seconds`), longer than AIuditor's default model-review deadline (4s).
- Sends a stable `request_id` for each canonical request-body generation. Repeated reviews of the same body within one proxied call reuse that id so AIuditor can replay content-review results while re-running route and access policy. A changed body (modify, compaction, notes) gets a new `request_id`.
- Forwards merged flags to the user-facing harness on `X-Conductor-AIuditor-Flags` as a JSON array. The harness decides whether to continue, block, or ask for approval; Conductor does not block on flags alone.

When AIuditor has content review **off**, responses omit `flags` and behavior matches the pre-rollout contract.

## Related docs

- [Production model review](../production-model-review.md)
- [AIuditor hop](../aiuditor.md)