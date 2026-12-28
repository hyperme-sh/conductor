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

This package has synthetic unit coverage only. It is not registered on a listener.
The next step is to bind authenticated runtime sessions to Plane and the current
policy and budget providers, then expose discovery and invocation on the negotiated
MCP transport. Existing profiles remain unchanged. Code Mode is separate.
