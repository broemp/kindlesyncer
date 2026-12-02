# Project status

## Objective

Build a small server that bridges Amazon Kindle reading progress and a KOReader-compatible kosync server. A small, polished web interface is **phase 2**, not part of the initial server implementation.

## Current milestone

**Protocol guide and current boundary.** See [human-readable sync and protocol guide](SYNC_PROTOCOL.md). Deployed backend commit `1bb8b0c…` supports manual 10/32-character native PDOC IDs; one 32-character read succeeded for one document. This revision's frontend organizes Connections, Documents and Settings; verify the running image before assuming it includes these screens. Catalog selection does not read progress. Local-file KOReader engine experiments do not establish cloud-CDE conversion, and native writes/automatic bidirectional sync remain unimplemented.

**Historical: 32-character manual PDOC progress candidate before deployment.** Deployed commit `248d2b4…` is healthy, and the human confirmed the catalog works in the server UI. The new candidate accepts exactly 10 or 32 ASCII alphanumeric identifiers for a manual progress read, preserving case and the full signed sidecar key. Selection fills the input only; a separate explicit read is required. Unsupported formats remain intact and disabled. No actual 32-character native progress response has been verified; mappings/config remain 10 characters, and native SET and locator conversion remain blocked. Offline full Go/race/vet/module and UI checks passed; focused review is ongoing. No provider calls were made for this candidate. See [validation](VALIDATION.md).


**Historical last deployment: consent-gated raw catalog capture.** Image `362dea1f…` (12,418,216 bytes, Go1.27.4; 40-input manifest `8619dd8b…`) was observed healthy. The configured RAW window expired `2026-12-01T20:10:19Z` without renewal. The planned next rollout leaves the raw environment and mount off. The previous `native_library_unsupported_response` / `catalog_schema` / `success_false` cause remains unknown. Source review #5 closed conditionally on exclusive same-UID namespace mutation; the non-atomic check/unlink risk was accepted, not fixed. Synthetic live-tmpfs archive/filter and runtime gates passed. Only Compose image, raw deadline and private tmpfs changed. All protected contents and recorded security fields/xattrs matched except exactly three forward read-atime advances (admin.env and two tenant credential/registry paths), expressly accepted by the technical owner for this cutover only; nothing was restored. Authelia, routes and logging remained unchanged. See [chooser guide](AMAZON_DOCUMENTS.md), [operations](OPERATIONS.md#temporary-catalog-diagnostics), [deployment](DEPLOYMENT.md) and [validation](VALIDATION.md).

## Historical milestones

The records below describe earlier states and images, not the current deployment.

**Historical manual native PDOC read probe rollout.** Existing SSO and saved native credentials can now be checked with an explicit ASIN form, without local setup or re-registration. Own-tenant session+CSRF/Origin, bounded signed HTTPS GET, exact string locations/provenance, singleflight60s/shared gate and session/credential generation checks; no implicit polling, persistence, writes or sync. Independent127 top-level+321 subtests/race/vet/modules/static amd64+arm64/4Node and integrated TLS mock-OIDC/current UI/API plus actual pending completion/delete races passed; focused review closed. Then-active image5120d62360c28ba52638dc8b67c6e7b047baa2e2650fd24ef4b57e6ffa91c424,12,262,568bytes/Go1.27.4,33-input manifesta955fcc2…; private runtime/auth/assets/topology passed. All state/credentials contents/security metadata preserved; two normal startup-read atime advances in first attempt are disclosed, image-only rollback then authorized retry had no further deltas. No actual native read was performed. Human explicit PDOC probe remains the live compatibility boundary; reverse writes and locator conversion remain unimplemented. See NATIVE_PROGRESS_PROBE.md and DEPLOYMENT.md.

**Actual sync investigation after successful user login/registration.** The user confirmed live SSO and saved device credentials. No native progress or sync implementation is claimed from that success. Source research found an experimental signed PDOC-read candidate, but no adequately evidenced native SET contract, and standard KOReader requires a real page/XPointer rather than percentage-only progress. Remote CDE location-to-KOReader conversion remains unestablished. Purchased-versus-Send-to-Kindle and original EPUB availability are awaiting user clarification. No sync writes, live provider tests or new source-code changes were made for this investigation. See research/native-progress-sync-contract.md for pinned protocol evidence and next implementable boundaries.

**Authelia callback compatibility fix deployed.** The first human callback contained code/iss/scope/state; scope was incorrectly rejected before token exchange. Singleton scope is now ignored metadata, never authority. Realistic fixtures/regression/replay/duplicate/no-exchange guards, full Go/race/vet/repeated tests/Node and actual Chromium cross-site TLS mock A→B→A passed; focused review closed. Built and app-only deployed imageddc7ee20… with new manifestd6400c99…, static scratch/Go1.27.4/network-none smoke and private HTTPS/API/redirect/routing/topology checks. All protected state/config/secret/Authelia metadata+contents equal; only Compose image changed. Fresh human login from application root is required; do not replay the old callback. Live token/claims/tenant stages remain unverified, legacy owner unset.

**Historical OIDC and per-user workspaces rollout.** At that milestone Artemis ran accepted patched imageddc7ee20154eb38533f4fa6822f04af08f29b3257bd1d51aee520f4cee73ea28 (12,229,800 bytes, Go1.27.4), OIDC issuer https://auth.broe.me/client kindlesyncer with validated Authelia4.39.28 code/S256/client_secret_basic/two_factor setup. Per-principal DB/vault/mappings/Manager/pollers are isolated by verified issuer+subject; shared legacy bearer/login is disabled. Independent116 top-level+290 subtests/race/vet/static amd64+arm64 and actual cross-site mock-TLS Chromium A→B→A tests passed, scoped source review closed and isolated image smoke passed. Actual deployment/restart passed private HTTPS/assets/metadata/API401/issuerredirect/secureflowcookie/SSOUI/public404/oneapp/noports/compose-only checks. Existing legacy DB/vault/key/config contents+metadata unchanged, admin secret preserved. **Legacy owner remains unset; first login is empty and cannot claim old data.** Human SSO/MFA and explicit verified-subject owner assignment remain. No user token exchange or Amazon/kosync/native-registration action occurred. Config/evidence: AUTHENTICATION.md and DEPLOYMENT.md; private transaction oidc-activation.4tthf91c. Current source changes are not yet committed/pushed. Native progress reading/writes remain unimplemented.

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

One manual native PDOC read succeeded, but other documents and markets remain experimental. The next research boundary is same-edition identity and a verified native-to-KOReader coordinate contract; Cloud Reader remains separate. Amazon writes require a verified protocol and device propagation check. Bidirectional sync is NOT complete. The UI in this revision may differ from an older running image. See [sync guide](SYNC_PROTOCOL.md) and VALIDATION.md for evidence and remaining gates.
