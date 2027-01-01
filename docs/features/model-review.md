# Optional route review

[Decision design](https://github.com/hyperme-sh/docs/blob/main/design/ai-service.md)

After deployment of decision.model_review, set CONDUCTOR_AI_SERVICE_URL and a
distinct CONDUCTOR_AI_SERVICE_TOKEN bearer for the existing
CONDUCTOR_AIUDITOR_TENANT_ID tenant. Leave the URL unset to disable the call.

Production routing asks for advice once per task step with a linked UUID.
The [trusted issuer](https://github.com/hyperme-sh/plane/blob/main/docs/features/ai-decision-journal.md#issuer-task-binding)
binds that UUID to the tenant and conductor caller before routing. An unknown
or expired task keeps deterministic routing without a background retry.
Local task names, captured destinations, money-limited requests and refusal
retries retain existing routing. The current configuration has one model per
tier, so a suggestion can only confirm that model. The final AIuditor check
still applies. The operation keeps the suggestion in memory and uses existing
routing on timeout, refusal, invalid output or replay.

Local-only requests skip optional advice unless its destination is loopback.

After decision.model_selection is deployed, CONDUCTOR_AI_MODEL_SELECTION=true
selects that class instead of model review for the operation. The class forms
part of the stable request ID. Selection uses the same permitted tier and
existing capability, locality, budget, credential and final review checks.
A single eligible candidate needs no inference by ai-service.


All destinations require HTTPS, including loopback.
