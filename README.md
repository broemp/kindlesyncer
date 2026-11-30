# KindleSyncer

A small server project to bridge reading progress between Amazon Kindle and a KOReader-compatible kosync server.

**Current milestone:** an experimental **read-only observer** with a web UI, encrypted connections, optional native registration and an optional **OIDC multi-user mode**. OIDC users have isolated connections, mappings, observations and background jobs. The OIDC candidate is implemented and fixture/browser-tested; live provider configuration and activation are separate. Bidirectional synchronization and native Kindle progress reading are not implemented.

## Findings

- No supported public Amazon reading-progress API was found. The experimental adapter uses private Cloud Reader interfaces with user-supplied session credentials, not native Kindle emulation.
- Community code contains a candidate Amazon write request, but this project has not verified its behavior or propagation to Kindle devices.
- Kindle positions and KOReader EPUB XPointers are different coordinates. A percentage is not a valid replacement for an XPointer. Explicit book pairing does not solve location conversion.
- kosync writes are last-write-wins and cannot atomically protect against competing updates.

Consequently, the application must not change either provider's progress until write behavior, same-edition location mapping and conflict policy are validated. The kosync library includes an explicit-position write method for future use, but the observer does not use it.

## Documentation

- [Project status and work tracker](docs/STATUS.md)
- [Architecture and delivery gates](docs/ARCHITECTURE.md)
- [Amazon research and adapter contract](docs/research/amazon.md)
- [kosync research and adapter contract](docs/research/kosync.md)
- [Setup and operations](docs/OPERATIONS.md)
- [OIDC / Authelia and per-user workspaces](docs/AUTHENTICATION.md)
- [Validation evidence and remaining live checks](docs/VALIDATION.md)
- [Verified Artemis deployment and access](docs/DEPLOYMENT.md)
- [GitHub Actions and GHCR image publishing](docs/CI.md)

## Development

The module minimum is Go1.24; use a currently security-supported patched compiler. CI and the Docker builder use Go1.27. SQLite uses the pure-Go `modernc.org/sqlite` dependency; neither a Python runtime nor CGO is needed.

```sh
go build -o bin/kindlesyncer ./cmd/kindlesyncer
go test ./...
go test -race ./...
go vet ./...
```

Race testing requires CGO and a supported C development toolchain; the production binary does not. Current independent OIDC execution passed116 top-level tests plus290 subtests, fresh race/vet/module verification, static amd64+arm64 builds and all UI handler tests. Real Chromium passed cross-site TLS mock-IdP A→B→A login, cookie selection/session rotation, isolated mappings, logout clearing and320px layout. An isolated Go1.27.4 scratch-image build and network-none legacy health smoke also passed. This is not live Authelia/Amazon acceptance or an exhaustive security guarantee. See [validation](docs/VALIDATION.md) for executed evidence and live-provider limitations.

Production on Artemis uses a **compose-only directory**: `/mnt/apps/v2/services/kindlesyncer/compose.yaml`. Persistent data, secrets and configs live separately under `/mnt/apps/v2/state/kindlesyncer`; the admin token is in its private `admin.env`. Builds are staged outside the production directory.

## Minimal container and CI

The Dockerfile uses a **`FROM scratch`** runtime: one stripped static application binary, HTTPS CA certificates, default config and necessary directories. There is no runtime shell, package manager or separate healthcheck binary. The independently built OIDC candidate is **12,229,800 bytes (~11.7MiB)**; it is not promoted to production by this feature work. Artemis runs one app container directly behind Traefik; the relay has been removed. Docker health invokes `kindlesyncer --healthcheck-url http://127.0.0.1:18080/health` without credentials.

The GitHub workflow tests the app and smoke-tests the amd64 image before publishing a `linux/amd64` + `linux/arm64` image to GHCR. PRs cannot publish; eligible default-branch pushes and version tags can. The repository is https://github.com/broemp/kindlesyncer on main. Current worktree changes are not automatically committed/pushed; verify the latest commit before expecting new features in CI. The prior workflow baseline was linted; the new supported-toolchain/UI-test selection changes have not been rerun through actionlint because the tool is unavailable. GitHub-hosted check results and GHCR publication must be verified in Actions; a push alone is not evidence that either passed. See [CI.md](docs/CI.md).

## OIDC and per-user workspaces

Set `KINDLESYNCER_AUTH_MODE=oidc` and configure a trusted issuer, confidential client ID, private client-secret file, master key and exact HTTPS public origin. See [Authelia setup and ownership](docs/AUTHENTICATION.md). OIDC uses verified issuer+subject identities—not email or proxy headers—and disables the global admin bearer/login paths. Each user starts with empty private connections and mappings; existing legacy credentials are never claimed by first login. An explicit verified owner subject is required to reuse them. Local logout does not end the IdP's SSO session. OIDC `--once` is unsupported; background jobs reopen at startup.

## Run the observer (legacy mode)

Copy `config.example.json` to `config.local.json`, replace the placeholder book mapping, and configure the admin token and private vault master key as described in [operations](docs/OPERATIONS.md). Existing environment-based provider provisioning remains supported in legacy mode only; OIDC users never inherit global provider credentials. Then:

```sh
# Fetch and persist one observation cycle.
bin/kindlesyncer --config config.local.json --once

# Run the localhost API and background observer.
bin/kindlesyncer --config config.local.json
```

The API listens on `127.0.0.1:8765` by default. In legacy mode the UI login uses the admin API token; authenticated users can connect, test and disconnect Cloud Reader and kosync without restarting. `GET /health` is public; status and books require a session or, in legacy mode only, a bearer token. Protect SQLite state as private reading data. See [deployment documentation](deploy/README.md) for Docker setup and [verified deployment](docs/DEPLOYMENT.md) for Artemis access. Open **https://kindlesyncer.broe.me** on the local network using local DNS (`10.0.0.200` → `10.0.0.2`). Only local Traefik is routed; public/external ingress remains unrouted. The application joins Traefik's Docker network with no host networking or published ports; there is no relay. Explicit container-network binding requires the configured HTTPS origin, while standalone defaults remain loopback-only.

Automated validation uses synthetic offline fixtures and loopback-only tests. The user has reported Amazon device creation and registration failures; those do not establish usable native progress access. Real kosync interoperability, native progress and cross-device propagation remain unverified.

Optional experimental native registration uses an Amazon sign-in URL and a manually pasted final Amazon URL, with explicit consent to create an account device. It stores native credentials separately from Cloud Reader; progress access remains `registered_unverified`, with no signed native progress reader or interoperability guarantee. Local deletion does not revoke the Amazon device. The project is not affiliated with Amazon or KOReader; no DRM circumvention, content downloading, password collection or account-protection bypass is included.
