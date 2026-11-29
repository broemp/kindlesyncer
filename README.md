# KindleSyncer

A small server project to bridge reading progress between Amazon Kindle and a KOReader-compatible kosync server.

**Current milestone:** an experimental, single-user **read-only observer**, with a web UI, encrypted connection management and optional experimental native registration. Offline/browser validation passed and the Docker service is deployed and healthy on Artemis. Bidirectional synchronization is not implemented.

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
- [Validation evidence and remaining live checks](docs/VALIDATION.md)
- [Verified Artemis deployment and access](docs/DEPLOYMENT.md)
- [GitHub Actions and GHCR image publishing](docs/CI.md)

## Development

Go 1.24 or later is required to build and test. SQLite uses the pure-Go `modernc.org/sqlite` dependency; neither a Python runtime nor CGO is needed.

```sh
go build -o bin/kindlesyncer ./cmd/kindlesyncer
go test ./...
go test -race ./...
go vet ./...
```

Race testing requires CGO and a supported C development toolchain; the production binary does not. Current diagnostic validation passed 97 top-level tests plus237 named subtests, fresh race/vet/static amd64 checks and repeated classifier probes. Prior regional JS actual-handler checks were reused for the unchanged UI. Prior unchanged topology/helper and healthcheck evidence was reused. Earlier Chromium smoke is historical baseline evidence; the new regional UI was tested with actual-handler Node fixtures and deployed HTTPS asset checks, not a fresh browser run. Earlier arm64 cross-builds were not rerun for this patch. See [validation](docs/VALIDATION.md) for executed evidence and live-provider limitations.

Production on Artemis uses a **compose-only directory**: `/mnt/apps/v2/services/kindlesyncer/compose.yaml`. Persistent data, secrets and configs live separately under `/mnt/apps/v2/state/kindlesyncer`; the admin token is in its private `admin.env`. Builds are staged outside the production directory.

## Minimal container and CI

The Dockerfile uses a **`FROM scratch`** runtime: one stripped static application binary, HTTPS CA certificates, default config and necessary directories. There is no runtime shell, package manager or separate healthcheck binary. The deployed application image is **10,947,776 bytes (~10.4MiB), about44% smaller** than the previous image. Artemis runs one app container directly behind Traefik; the relay has been removed. Docker health invokes `kindlesyncer --healthcheck-url http://127.0.0.1:18080/health` without credentials.

The GitHub workflow tests the app and smoke-tests the amd64 image before publishing a `linux/amd64` + `linux/arm64` image to GHCR. PRs cannot publish; eligible default-branch pushes and version tags can. The workflow is defined and linted, and the project is now pushed to https://github.com/broemp/kindlesyncer on main. GitHub-hosted check results and GHCR publication must be verified in Actions; a push alone is not evidence that either passed. See [CI.md](docs/CI.md).

## Run the observer

Copy `config.example.json` to `config.local.json`, replace the placeholder book mapping, and configure the admin token and private vault master key as described in [operations](docs/OPERATIONS.md). Existing environment-based provider provisioning remains supported. Then:

```sh
# Fetch and persist one observation cycle.
bin/kindlesyncer --config config.local.json --once

# Run the localhost API and background observer.
bin/kindlesyncer --config config.local.json
```

The API listens on `127.0.0.1:8765` by default. The UI login uses the admin API token; authenticated users can connect, test and disconnect Cloud Reader and kosync without restarting. `GET /health` is public; status and books require a session or bearer token. Protect SQLite state as private reading data. See [deployment documentation](deploy/README.md) for Docker setup and [verified deployment](docs/DEPLOYMENT.md) for Artemis access. Open **https://kindlesyncer.broe.me** on the local network using local DNS (`10.0.0.200` → `10.0.0.2`). Only local Traefik is routed; public/external ingress remains unrouted. The application joins Traefik's Docker network with no host networking or published ports; there is no relay. Explicit container-network binding requires the configured HTTPS origin, while standalone defaults remain loopback-only.

Validation uses synthetic offline fixtures and loopback-only transport/API tests. Amazon login, private endpoint behavior, real kosync interoperability and Kindle propagation have **not** been live-tested.

Optional experimental native registration uses an Amazon sign-in URL and a manually pasted final Amazon URL, with explicit consent to create an account device. It stores native credentials separately from Cloud Reader; progress access remains `registered_unverified`, with no signed native progress reader or interoperability guarantee. Local deletion does not revoke the Amazon device. The project is not affiliated with Amazon or KOReader; no DRM circumvention, content downloading, password collection or account-protection bypass is included.
