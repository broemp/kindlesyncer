# Project status

## Objective

Build a small server that bridges Amazon Kindle reading progress and a KOReader-compatible kosync server. A small, polished web interface is **phase 2**, not part of the initial server implementation.

## Current milestone

**OIDC and per-user state implementation in progress.** User requested Authelia-compatible sign-in and an independent KindleSyncer workspace per user. Approved contract: OIDC_MULTIUSER_PLAN.md; setup draft: AUTHENTICATION.md. Optional OIDC mode will use issuer+subject identity, confidential auth-code/S256/state/nonce validation, server-side sessions and per-principal DB/vault/mappings/connection manager/pollers. Legacy mode stays default; global legacy bearer/login is disabled in OIDC mode. First login cannot claim real existing credentials: explicit legacy owner binding is required. Backend and UI are implemented; independent execution passed116 top-level+290 subtests/race/vet/modules, static amd64+arm64 and real Chromium cross-site TLS mock-IdP A→B→A isolation. Candidate image474ec56d... (12,229,800 bytes) built with actualGo1.27.4 and passed network-none legacy health smoke, not deployed. Whitespace hygiene fixed. Focused independent backend/UI boundary review is CLOSED with no confirmed blockers. Current govulncheck evidence has no Linux reachable/imported-package finding; an existing Windows-only required-module finding remains documented. This is not a comprehensive security guarantee. Source/UI/image implementation is ready; live activation is waiting for the actual issuer/client/private secret and explicit owner decision. Actual issuer/client/private secret and owner decision are required before live activation. No Authelia or production auth-mode changes yet. This does not implement native progress reading or writes.

**Endpoint-specific reason extension deployed.** Exact InvalidToken at response.error.code alone maps to fixed amazon_invalid_token, in addition to the seven standard OAuth categories. Independent98 top-level+254 subtests/race/vet/build/20 repetitions passed; image204a8e659c425c7b49520681e83f94efd5da949f9938f09180bef6b9f6f650d2 deployed with HTTPS/auth/CSRF/public404/restart acceptance. Whole opaque state/metadata unchanged, including no vault rewrite; one app/no relay/no ports/compose-only root retained. No live registration/provider requests or use of the user's pasted URL. Earlier400 reason and DE acceptance remain unknown; this diagnostic label is not an expiry diagnosis. Post-push diagnostic source changes are not yet committed/pushed.

**Follow-up400 diagnostics and native-client research.** User provided a second start200/completion-upstream400 event sequence after the regional update. No rejection reason can be recovered from those logs; the prior non200 path discarded the response. A diagnostics-only candidate now reads bounded error JSON in memory and retains only seven exact standard OAuth reason values, otherwise unknown; no free-text/body/unknown field is logged. The initial candidate was rejected for a global duplicate-key gap; the corrected implementation passed independent97 top-level+237 subtests, race/vet/build/20 repetitions and duplicate/depth probes. Corrected image99227e4d9bf98945e034747b7bbff3a1099ab781180635e0339cd305517130d3 (10,947,776 bytes) is deployed, with HTTPS/auth/CSRF/public404/restart acceptance and full protected-state metadata/content equality. Compose/config/route/network unchanged; rejected image and both verified temporary contexts removed. Native Android/iOS protocol research is complete in research/native-kindle-app-emulation.md: community signed PDOC read is a lead, but a genuine complete app profile/native progress write/device propagation remain unestablished. No live provider requests or retries.

**German registration support deployed and healthy.** Coherent Flyleaf US/DE profiles, an explicit selector defaulting to Germany, transaction-bound endpoints and backward-compatible encrypted marketplace storage passed independent93 top-level+227 subtests/race/vet/20 package repetitions/JS actual-handler checks. Image-only update deployed sha256:565c10904a4dfb17e0ad9826da5320ccf08734d913e27c6c16346f89d8afa356 (10,935,488 bytes), with trusted HTTPS/auth/CSRF/assets/public404/restart acceptance. Entire persistent state contents+metadata unchanged; vault not rewritten. Existing registration status is registered_unverified / marketplace=us, the legacy in-memory interpretation—not a new German registration. No provider requests or registration START/COMPLETE occurred during deployment. Earlier400 cause and live DE acceptance remain unconfirmed; region incompatibility is plausible, not diagnosed. One-container/no-relay/no-published-ports/compose-only layout preserved.

**Relay removed; single-container direct bridge cutover complete.** Exactly one healthy project container remains, kindlesyncer-kindlesyncer-1, on Traefik's Docker bridge with no host networking, published ports or host18080/18081 listeners. Image sha256:4c60eb71f4d2221b5a71e8fee2c306bdea5f265ceb6caa9be7ed037397e4089f,10,919,104 bytes. Loopback defaults remain safe; explicit IPv4 wildcard opt-in requires valid HTTPS origin. Safe registration logging and clearer saved-credentials/native-reader-not-implemented copy are deployed. Independent83 top-level+190 subtests/race/vet/JS/9routing-helper checks passed, followed by actual trusted HTTPS/auth/CSRF/public404/restart acceptance. All real native credentials and protected state/metadata preserved; no provider/account actions. Compose-only root and cleanup verified.

**Registration compatibility/diagnostic patch deployed and healthy.** Source comparison found a real PEM-only versus base64-DER mismatch, but the original user's failure cause remains unconfirmed. Strict DER/PEM framing, source-matching serial format and safe error categories passed closure review and independent validation (70 top-level+155 subtests, race/vet/build and100 focused repetitions). That milestone used image `sha256:dc9e4ac0c6b50f61903be1ed584a28b04435955764691b03f6b3489642d6d1e7`; the current regional image supersedes it. Actual synthetic invalid-URL completion returned safe typed `registration_url_invalid` without contacting Amazon. No user auth URL/code/cookie/token was collected and no account retry was performed.

**Compose-only cleanup complete and verified.** `/mnt/apps/v2/services/kindlesyncer` contains exactly compose.yaml, no hidden files. State/admin.env/data/secrets/config moved intact to `/mnt/apps/v2/state/kindlesyncer`; rollback/routing maintenance lives under `/mnt/apps/v2/maintenance/kindlesyncer`. Full metadata/content equality and healthy trusted HTTPS/auth/CSRF/private-only routing passed. Registration patch image update is complete; off-folder temporary build staging was removed, all persistent state/metadata preserved and trusted HTTPS/auth/CSRF/restart checks passed. No provider/account actions.

## Prior accepted minimal-image/local-routing milestone

**Scratch image and local Traefik deployment complete:** https://kindlesyncer.broe.me (use local DNS10.0.0.200 →10.0.0.2). One application healthy, relay removed; public/external entrypoint404 verified. Current app image10,919,104 bytes (~44% smaller than the original). Source is now committed and pushed to https://github.com/broemp/kindlesyncer on main; origin is configured. GitHub Actions definition is reviewed and actionlint-clean. GitHub-hosted check results and GHCR publication are not yet confirmed; no manual workflow/release was triggered.

| ID | Work | Executor | Status |
| --- | --- | --- | --- |
| C1 | Current Artemis verification and local-only Traefik route | artemis-discovery | Complete; trusted HTTPS/auth/CSRF/private route and public404 verified |
| C2 | FROM scratch runtime and in-binary healthcheck | scratch-runtime | Complete; static amd64/arm64 builds and health smoke passed |
| C3 | GitHub Actions tests, build and GHCR publishing | github-image-pipeline | Defined, SHA-pinned, reviewed, actionlint passed and pushed to GitHub; hosted results/publication unconfirmed |
| C4 | Explicit trusted HTTPS origin/session integration | proxy-origin-support | Complete; origin/Host/Secure-cookie tests passed, forwarded headers ignored |
| C5 | Validation, minimal image rebuild/deploy and final docs | Lead + agents | Complete; 61 tests+66 subtests, race/vet/static builds/actionlint and real scratch/TLS/restart acceptance passed |

## Prior deployed web UI milestone

**Web UI, connection setup and Docker/Artemis deployment complete.** The initial isolated Docker service ran healthy on Artemis, loopback-only at `127.0.0.1:18080`, accessed through SSH; the current milestone above supersedes browser access with local Traefik HTTPS. No public/LAN credential form or unrelated service changes. Native registration is experimental and distinct from Cloud Reader progress access. See DEPLOYMENT.md for access, accepted image and actual checks.

| ID | Work | Executor | Status |
| --- | --- | --- | --- |
| W1 | Native authentication implementation research | auth-lifetime-research | Complete; source-backed prototype possible, no live validation |
| W2 | Embedded web interface | webui-assets | Complete; assets, JS and actual desktop/mobile browser smoke passed |
| W3 | Session/CSRF, encrypted vault, connection management and integration | webui-backend | Implemented; full test/race/vet passed; internal review no findings |
| W4 | Experimental native PKCE registration package | amazon-registration | Implemented; tests/race/vet passed; focused review no findings; no live calls |
| W5 | Container and deployment preparation | artemis-discovery | Complete; real image built and hardened runtime verified |
| W6 | Documentation | webui-docs + Lead | Complete; setup, protocol limitations, validation and actual deployment recorded |
| W7 | Security/correctness review and offline validation | reviewers + webui-validation | Complete: reviews clear; 53 tests +35 subtests, race/vet/build and Chromium smoke passed |
| W8 | Authorized container build/deploy and smoke on Artemis | artemis-discovery | Complete; healthy, auth/CSRF/API/loopback/permissions/restart checks passed |

## Prior accepted Go milestone

**Go rewrite complete and accepted.** The original Python observer (33 offline tests) served as the behavioral specification and has been retired. The Go implementation passed 29 top-level tests (45 passes with named subtests), fresh race tests, vet, formatting, normal and CGO-disabled builds, and offline persistence/API smoke. It preserves the read-only scope. Protocol investigations are complete from public sources. No Amazon login, device registration, or live sync has been attempted. No credentials have been supplied. Full bidirectional synchronization is gated on verified Amazon writes and valid cross-reader location mapping; the observer is not that completed bridge.

## Go migration tracker

| ID | Scope | Executor | Status |
| --- | --- | --- | --- |
| G1 | Shared package contracts and pure-Go SQLite dependency | Lead | Contracts published; module dependency downloaded |
| G2 | Amazon/kosync adapters and synthetic fixture tests | go-providers | Complete; review findings fixed and closure verified |
| G3 | Configuration, SQLite observer and local HTTP API | go-observer | Complete; review findings fixed and closure verified |
| G4 | Composition, provider safety policies and CLI | go-app | Complete; lifecycle/cancellation tests passed |
| G5 | README, operations, architecture and protocol contracts | go-docs + Lead | Complete; migration differences and limitations recorded |
| G6 | Integrated build/test/race/vet and parity review | validator + two bounded reviewers | Complete; fresh post-fix validation passed, no remaining code findings in closure scope |
| G7 | Retire Python implementation and packaging | Lead | Complete; removed src/, tests/ and pyproject.toml after Go acceptance |

See [GO_REWRITE.md](GO_REWRITE.md) for migration contracts and acceptance criteria. No change to live-sync or web-UI scope is implied.

## Original Python milestone tracker (historical)

| ID | Work | Executor | Status | Acceptance criteria |
| --- | --- | --- | --- | --- |
| R1 | Amazon progress, APIs, authentication, device emulation feasibility | Amazon researcher | Complete (not live-tested) | No supported public API found; private web path and native-device prior art documented |
| R2 | kosync API, auth, identifiers and position semantics | kosync researcher | Complete (source inspection, not live-tested) | Upstream-backed protocol contract and mapping constraints |
| P1 | Architecture, scope and implementation plan | Lead | Complete for observer | See ARCHITECTURE.md; writes and mapping explicitly gated |
| I1 | Observer server foundation and configuration | observer-service implementer | Complete; reliability follow-up passed 10 focused tests | Local authenticated API, SQLite, configuration and tests |
| I2a | kosync adapter, mock tests and research documentation | kosync implementer | Complete; 8 adapter tests passed after review fixes | Explicit-position API; verified TLS; no redirects or automatic write retries; not live-tested |
| I2b | Experimental read-only Amazon adapter and research docs | amazon-client implementer | Complete; 7 adapter tests passed after review fixes | Fixture-tested reads, supplied credentials, no login bypass or push |
| I2c | Cross-reader locator conversion | Unassigned | Blocked: validated mapping required | Same-edition positions, not fabricated percentage-to-XPointer |
| I3 | Integration, CLI and persistent observer orchestration | composition implementer; Lead accepts | Complete; 8 focused tests passed | Runnable observer, provider backoff/auth pause; no provider writes |
| V1 | Automated validation and limitations review | validator | Complete: 33 tests, CLI/config/compile and offline persistence smoke passed | No live compatibility claimed; packaging installation not tested |
| D1 | Setup and operational documentation | Lead + implementation agents | Complete for observer milestone | Setup, findings, limitations and remaining work recorded |
| UI1 | Small, polished web UI | To assign in phase 2 | Deferred | Scope to be decided after server contracts stabilize |

## Delivery rules

- Research precedes Amazon integration decisions.
- Public, supported APIs are preferred; private protocols and device registration must be labeled as unofficial.
- Never store credentials or tokens in source control or print them in logs.
- Never claim live interoperability from mocked tests.
- Reading positions from different formats are not presumed interchangeable.
- Each active task has one executor; the Lead owns scope, integration and acceptance.
- Progress and blockers are recorded here as work resolves.

## Outstanding inputs

Deployment is complete on Artemis; Amazon marketplace/live account compatibility remains unverified. Next: user-driven Amazon sign-in/experimental registration acceptance or Cloud Reader setup, authorized progress reads and kosync testing (do not share credentials in chat), then same-edition locator mapping research. Native registration does not yet provide signed native progress access; Cloud Reader credentials remain separate. Amazon writes require a verified test-book protocol and device propagation check. Bidirectional sync is NOT complete. The web UI has now been delivered. See VALIDATION.md and DEPLOYMENT.md for evidence and remaining gates.
