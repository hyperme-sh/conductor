# Packaging

Linux packages follow the Visor bundle shape so Conductor can be installed beside it.

Visor (`hypermesh-visor`) builds on pull requests with `packaging/package.sh` and [nfpm](https://github.com/goreleaser/nfpm). A raw binary, a `.deb`, and a `.rpm` are named `hypermesh-visor-x86_64` and `hypermesh-visor-aarch64`, plus `checksums.txt`. The package version comes from `Cargo.toml`. A `v*` tag that matches that version is the only publish path (`softprops/action-gh-release`). Other builds use `<version>~ci.<sha>`. There is no Homebrew formula and no package signature; the checksum file is the integrity check.

Conductor uses the same asset names and the same `~ci.<sha>` version, read from `VERSION`. `packaging/package.sh` writes:

- `dist/hypermesh-conductor-x86_64` and `.deb` / `.rpm`
- `dist/hypermesh-conductor-aarch64` and `.deb` / `.rpm`
- `dist/checksums.txt`

The deb and rpm install `/usr/bin/conductor`. CI builds those packages and does not publish a release or create a tag. Darwin and Windows raw binaries are built as extra client artifacts. They are not part of the Linux bundle.

## Dropping Conductor into the Visor package

Visor's `packaging/nfpm.yaml` installs several binaries in one package. Once a Conductor build exists, that file can add:

```yaml
  - src: ${CONDUCTOR_BIN}
    dst: /usr/bin/conductor
    file_info:
      mode: 0755
```

`packaging/package.sh` in Visor would set `CONDUCTOR_BIN` to the static `hypermesh-conductor-<arch>` binary from this repository's `dist/`. Alternatively the Visor package can depend on the `hypermesh-conductor` deb so the two packages upgrade separately. Either path uses the same `/usr/bin/conductor` location.

## Build inputs for the runtime contract test

`Dockerfile.runtime-contracts` copies only `go.mod`, `go.sum` and `internal/` into the
build stage, which is all the runtime image contract test compiles; it no longer copies
the whole checkout. The packager download in `.github/workflows/test.yml` is limited to
HTTPS, including redirects.

## WireGuard fallback on Linux

The optional `conductor-wg-transport@.service` instance supervises one dedicated WireGuard peer for Conductor. Provision the interface, peer, allowed IPs and mesh routes before starting it. Install the Host agent binary with the `wg-transport` subcommand at `/usr/local/bin/hypermesh-agent` and make `wg` available on the service path. The helper runs separately from the unprivileged Conductor process. Both must use the network namespace containing the interface. For an isolated container, run the helper in that namespace.

For an interface named `wgconductor0`, create a root-owned `/etc/hypermesh/conductor/transport/wgconductor0.conf` with the assigned Gateway public key, its ordinary WireGuard endpoint and its HTTPS origin. The file contains no WireGuard private key.

```ini
PEER_PUBLIC_KEY=<assigned Gateway public key>
UDP_ENDPOINT=<Gateway hostname>:51820
GATEWAY_URL=https://<Gateway hostname>
```

Start `conductor-wg-transport@wgconductor0.service`. Configure Conductor's normal model or AIuditor upstream with an address routed through that peer. The Gateway public endpoint must remain reachable outside the tunnel. The helper handles endpoint selection for that peer, including fallback to TCP 443. Conductor continues to enforce the configured upstream's application authentication and TLS policy.
