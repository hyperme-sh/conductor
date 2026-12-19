# Conductor agent instructions

Standing engineering, deployment, tagging, and AI workflow rules live in [FyberLabs/infra AGENTS.md](https://github.com/FyberLabs/infra/blob/main/AGENTS.md). Product design, architecture, and the feature roadmap live in [hyperme-sh/docs](https://github.com/hyperme-sh/docs).

## Repo-local guidance

- PR work runs unit and contract tests (`go test ./...`, Python checks under `.github/scripts/`, and `scripts/check-version-policy.py`). Integration and end-to-end coverage runs in the central nightly batch; see [docs/nightly.md](docs/nightly.md).
- Issue ownership and contract maps: [docs/issue-map.md](docs/issue-map.md).
- **Version freeze:** `VERSION`, `.github/version-policy.json`, and `scripts/check-version-policy.py` enforce the pre-0.24.0 freeze. Do not auto-create `vX.Y.Z` git or release tags on `main` push. Semver release tags stay explicit, owner-authorized actions so `version-policy.json` and `event=push` tag workflows stay consistent.
- **Runtime image publication:** After qualification on `main` push, CI publishes `ghcr.io/hyperme-sh/conductor/runtime:latest` and an immutable `sha-<revision>` tag. Do not publish `:test`, `:prod`, or other moving channel aliases.