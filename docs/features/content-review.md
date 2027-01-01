# Content review (Conductor client)

Product design: [hyperme-sh/docs `design/aiuditor-content-review.md`](https://github.com/hyperme-sh/docs/blob/main/design/aiuditor-content-review.md).

AIuditor service behavior: [hyperme-sh/aiuditor `docs/features/content-review.md`](https://github.com/hyperme-sh/aiuditor/blob/main/docs/features/content-review.md) (lands with content-review rollout).

## Production HTTP client

Configured `aiuditor.mode: "http"` uses `internal/aiuditor/ProductionHTTP`. The client:

- Decodes optional verdict `flags` (`flag_id`, `category`, optional `rule_id`, `severity`, `explanation`), and optional `enterprise_outcome` / `ticket_id` ([aiuditor#176](https://github.com/hyperme-sh/aiuditor/pull/176)). Known fields are validated strictly; other verdict JSON fields are ignored so later AIuditor additions do not fail closed. **Contract evolution:** new restrictions must arrive as `action: "deny"` (or another existing fail-closed action). New fields may only add information (for example `flags`); they must not tighten policy on their own. See [design/aiuditor-content-review.md](https://github.com/hyperme-sh/docs/blob/main/design/aiuditor-content-review.md). `category`, `explanation`, and `ticket_id` lengths are checked in Unicode characters to match AIuditor. Within one verdict and when merging harness flags across repeated reviews, Conductor deduplicates by `category` plus `rule_id` (same category with an empty `rule_id` counts as one slot). Enterprise fields are validated and ignored for harness forwarding until a harness contract exists; Conductor does **not** send `enterprise_context` on review requests.
- Copies the optional harness header `X-Conductor-Conversation` into `conversation_id` on route, payload, compaction, OCR and refusal reviews. The header stays out of provider requests. With no header, the field is omitted.
- Retains optional `consult_summary.result` and `consult_summary.text` as supplied by AIuditor. Malformed summaries are ignored. The summary has no effect on routing or actions and is neither cached nor displayed.
- Uses a default and minimum `aiuditor.timeout_seconds` of 10 seconds. Match `AIUDITOR_CONDUCTOR_REVIEW_TIMEOUT_SECONDS` on AIuditor and keep its cascade deadline at least one second shorter. See the [shared review design](https://github.com/hyperme-sh/docs/blob/main/design/aiuditor-content-review.md).
- Sends a stable `request_id` per canonical request-body generation for **logging and correlation only**. AIuditor reuses stored content-review results from a **body/content key** (tenant, user, protocol, canonical body digest, locality, policy/heuristic/prompt versions)—not from `request_id`. Conductor rotates `request_id` when the body changes (modify, compaction, notes) so operators can correlate each generation; two production reviews of the same body in one proxied call may share that id while AIuditor replays the cached content review and re-runs route and access policy.
- Forwards merged flags to the user-facing harness on `X-Conductor-AIuditor-Flags` as a JSON array. The harness decides whether to continue, block, or ask for approval; Conductor does not block on flags alone.

When AIuditor has content review **off**, responses omit `flags` and behavior matches the pre-rollout contract.

## Related docs

- [Production model review](../production-model-review.md)
- [AIuditor hop](../aiuditor.md)
## Browser verification

For a browser session, send the tenant session in `Authorization: Bearer …`
and the original session in `X-Auth-Session-Token` together on the inference
request. The second header reserves the pair for review. Conductor removes
both before provider selection and adds them only to the outer HTTPS request
for a remote production-contract review, alongside its service and tenant
headers. AIuditor verifies the pair through Auth. Local reviews and the
legacy adapter receive neither header. Redirects are disabled.

An Authorization header alone still means a provider credential. Do not
pair provider credentials with a browser session token. Use a configured
provider credential for browser calls. Missing or ambiguous bearer values
with a session token return HTTP 400. Service-only callers remain supported
and cannot satisfy identity-gated flags.
