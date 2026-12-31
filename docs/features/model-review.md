# Optional route review

[Decision design](https://github.com/hyperme-sh/docs/blob/main/design/ai-service.md)

After deployment of decision.model_review, set CONDUCTOR_AI_SERVICE_URL and a
distinct CONDUCTOR_AI_SERVICE_TOKEN bearer for the existing
CONDUCTOR_AIUDITOR_TENANT_ID tenant. Leave the URL unset to disable the call.

Production routing asks for advice once per task step with a linked UUID.
Local task names, captured destinations, money-limited requests and refusal
retries retain existing routing. The current configuration has one model per
tier, so a suggestion can only confirm that model. The final AIuditor check
still applies. The operation keeps the suggestion in memory and uses existing
routing on timeout, refusal, invalid output or replay.

Local-only requests skip optional advice unless its destination is loopback.
Remote destinations require HTTPS. HTTP is supported only on loopback.
