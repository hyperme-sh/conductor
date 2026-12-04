# Private machine client helpers

The root-managed Host bridge uses `machine-context --plane HTTPS_ORIGIN` to
verify its configured assignment and `machine-prompt --socket PRIVATE_SOCKET`
to submit an owner-admitted turn. The first command reads a credential and binding
from stdin. The second reads a credential and `submission_base64`, preserving the
exact bytes whose digest the owner committed to Plane. Neither puts credentials
or prompts in arguments or diagnostics.

The host selects both destinations from its protected configuration, never from
Visor or editor input. The socket client checks private path ownership and peer
identity, uses a fixed machine-ingress path and never follows redirects or retries.
The existing ingress still verifies Plane admission and routes through AIuditor.
Closing the client cancels its upstream request; unknown outcomes are not replayed.

These helpers are the Conductor adapter for Visor #219 and hypermesh-vscode #9.
They do not create owner tasks or grant execution independently.

## Squad worker grants

The trusted worker launcher can run
`conductor worker-grant --plane HTTPS_ORIGIN` with the same enrolled machine
credential it uses for `coding-run`. Supply it on standard input in
`{"credential":"…","request":{…}}`. Keep it in Host. The command contacts
only the configured Plane origin, declines redirects, and returns no machine,
browser, or repository credential.

The request contains `version` (1), `tenant_id`, `bot_id`, `device_id`,
`assignment_id`, `session_id`, `project_id`, the Plane `task_id`,
`delivery_id`, `grant_id`, and `worker_generation`. The selected workspace
and delivery come from the committed Plane coding claim. Add one of these
`kind` values.

- `browser` returns only the `browser` grant. Its `browser_session_id`,
  `allowed_origins`, and `actions` define what Visor can attach. Include
  `browser_action` with `browser_session_id`, `origin`, and `action` to check
  an exact dispatch.
- `coding` returns only the `coding` grant. An optional `repository_action`
  with `repository`, `base_commit`, `destination`, and `action` checks an
  exact broker call. This command supplies authority for the caller's broker.
- `finish` closes the task after its admitted work completes. The response
  carries terminal status only.

The view echoes the binding and adds `source_task_id`, `workspace`, `state`,
`expires_at_ms`, and `grant_expires_at_ms`. Only an `active` view authorizes
dispatch. Check the exact scope before each call and stop work by the
short-lived `expires_at_ms`. A changed binding, refusal, pause, expired
grant, or failed check stops dispatch. Visor needs the selected browser scope
and deadlines through a protected Host operation, with the credential kept in Host.

[Visor browser consumer](https://github.com/hyperme-sh/visor/issues/332)
