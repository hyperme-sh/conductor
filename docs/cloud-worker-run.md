# One user-started Squad worker run

After Conductor prompt admission, Orchestrator placement on an ACA Job and
Plane coding claim, use `conductor worker-run --plane HTTPS_ORIGIN --broker-socket PATH`
inside the isolated worker. This command is a post-claim tool, never an agent
ingress. Supply private JSON on stdin with `credential` and `run`. The latter
contains the existing WorkerScope and one of these selections.

* `coding` uses repository, issue_number and base_commit. The broker checks
  out that revision, uses only the AIuditor-reviewed task change, pushes the
  scoped branch, opens a draft PR and returns CI status for that revision.
  The source task checkpoint carries the draft and revision to the reviewer.
  Model work stays on the existing admitted Conductor path.
* `browser` uses browser_session_id and one approved HTTPS origin. Navigate
  once to the origin and read text once. The broker checks redirects and
  the live origin before reading, stores at most 64 KiB privately on the task
  and returns only its artifact UUID. Release the isolated profile on stop,
  cancellation or expiry. There is no arbitrary script or URL input.

## Private broker contract

The ACA Job broker must implement one newline-delimited JSON exchange
per verified local socket connection before enabling this command. Read
`command` (lookup or submit) and `step`. Return one WorkerProgress JSON line
of at most 4096 bytes including the newline. It receives the scoped
action, source task, workspace, 256 MiB scratch ceiling, operation ID and
deadline. It owns credentials and scratch cleanup. Validate the current
unattended grant and generation at commit. Stop on disconnect, pause, revoke
or expiry. Enforce the granted token ceiling across the whole coding run.

Atomically bind delivery/kind/action to the exact scope and inputs in Plane.
Reject a changed binding. Lookup returns absent, pending or committed with
the same operation and source task. Submit once only after absence. A lost
response or pending state stops progress. Reconcile the same delivery before
any further writes. Persist each checkpoint and bounded result through the
existing private task and artifact path before reporting committed. Keep
the last confirmed checkpoint on replacement. No merge or deployment action
is defined. The broker implementation and installed CI fixture are separate
dependencies. Use a project-controlled HTTPS fixture for browser qualification.

## Later scheduled variant

A separate scheduler would need an expiring trigger grant bound to the
project, task, browser actions and origin. Deduplicate on grant ID and UTC
occurrence, allow one active run per grant and reject missed occurrences
after expiry. Every occurrence needs fresh worker admission and placement.
