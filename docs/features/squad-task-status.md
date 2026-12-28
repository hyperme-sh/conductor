# Owner status adapter

[HM-023](https://github.com/hyperme-sh/docs/blob/main/planning/roadmap.md)
starts with a single delegated task. The embedded [SDK projection](https://github.com/hyperme-sh/controlplane-sdk/blob/6ee3803976e8eca3ce6a7256fd2a2feeaee17291/src/spanopticon_sdk_gen/squad-task-status.json)
is copied unchanged. Refresh it with the SDK contract when the operation changes.

The internal adapter returns only the public tool from List. Call accepts a source
task UUID. A session-bound Access provider must resolve the current owner, scope,
budget and existing route on each invocation. AIuditor screens the typed read.
The trusted read callback must call [Plane](https://github.com/hyperme-sh/plane/blob/main/docs/features/squad-task-status.md)
with the original binding and return a bounded response. Keep session credentials,
authority fields and transport configuration outside model arguments and logs.
Refusals cannot trigger another route. The adapter records operation and outcome.

## Session host

Run `conductor squad-mcp CONFIG` as a dedicated Linux child of the trusted
owner launcher. Use the existing HTTP AIuditor configuration and matching
service tenant. Supply one bounded JSON grant over an inherited private pipe
on fd 3 and close the writer. Keep it out of arguments, profiles and logs.
The launcher must take the Plane HTTPS origin, bearer, tenant, selected route,
read allowance and expiry from the authenticated session. Only issue a grant
for an owner with forum:read. See Grant and Scope in internal/squadtool/owner.go.
The request is the original Plane assignment. The task ID is the admission
correlation ID. Never source grant fields from MCP input.

The Go MCP SDK negotiates stdio and handles cancellation. Each admitted attempt
spends one read even on refusal. Plane checks current authority on every read.
An exhausted or expired grant hides the tool. Close the child to revoke local
access or return to the existing profile. Reconnect requires a new grant.
The host opens no network listener. Code Mode stays unavailable.

PR CI uses in-memory MCP and synthetic Plane responses. Separate Python
environments run MCP 1.30.0 and 2.4.0 against the same Go stdio test peer.
Each prints the negotiated wire revision and checks discovery, a scoped read
and refusal of a different task. The fixture is absent from the shipped binary.
Cross-service qualification stays in
[Spanopticon](https://github.com/hyperme-sh/spanopticon/pull/304).
