# Validation evidence

## Manual PDOC identifier candidate

The candidate accepts exactly 10 or 32 ASCII alphanumeric characters for manual progress, preserving the complete value and case in the ADP-signed PDOC sidecar key. Synthetic tests verify unchanged transmission, chooser selection without a progress request, unsupported identifiers disabled, and continued rejection of 32-character mappings. Full Go normal/race/vet/module and UI suites passed per implementer; focused independent review and deployment remain pending. Flyleaf's public code passes MYCD identifiers unchanged to the native key, and community evidence describes 32-character personal-document identifiers; neither establishes an actual 32-character native progress response. No provider calls were made for this work.

## Historical AST CSRF/catalog validation

Current source uses `goja/parser` pinned at `v0.0.0-20251121114222-56b1242a5f86` (module declares Go1.20), parse-only with source-map loading disabled and bounded candidate and AST work; no JavaScript engine or evaluation is used. It selects the static classic inline top-level `var csrfToken`, not a generic component token. The narrow root-true/nonempty-valid-items exception overrides only nested false; other error/status, root-false, item and empty guards remain. Results remain experimental and incomplete.

Current full Go normal/race, vet, module verification and diff checks passed; targeted independent review #3 closed with no findings. Previous AST snapshot static amd64/arm64 builds passed; a fresh delivery build remains necessary. The current dependency scan used govulncheck v1.10.0 and the 2026-11-24 database: no reachable-symbol or imported-package findings, but module-only `x/text v0.3.8` GO-2026-5970/GO-2026-6629 and Windows-only `x/sys` GO-2026-5024 remain; this is **not zero vulnerabilities**. The module change makes older identical-module scan reuse obsolete.

A controlled local test of the patched full client succeeded through all three provider steps and returned a validated nonempty catalog with `source: amazon_website`, `experimental: true` and `complete: false`. The observed page exceeded the former 512-punctuation preflight; the sole production correction raises it to 1,024. Other parser/AST bounds, source-map disabling and response guards remain unchanged. A synthetic regression and full normal/race/vet/module/diff checks passed. Fresh registration resolved the earlier credential hold for this completed unit; credentials and buffers were cleaned, and further calls require authorization. The punctuation correction was subsequently deployed as `248d2b4…`, and the human confirmed the catalog in the server UI. No completeness, purchased-book or progress/write compatibility is implied. Native SET and locator conversion remain blocked.

## Historical consent-gated raw catalog capture

The 18-file source gate #5 closed conditionally, with the non-atomic check/unlink risk accepted rather than fixed under verified exclusive namespace and read-only operator conditions. Offline full Go/race/vet/module/build, five Node suites, seven syntax checks and Darwin fallback passed. Filter review #3 found no implementation defect; its low test-coverage finding was corrected in #4 and the 8 archive plus 14 filter tests passed. A synthetic live-tmpfs → PID-pinned archive → filter gate passed, not a live-provider validation. Metadata checks are best-effort, not authoritative quiescence.

The 40-input receipt matched; static amd64, arm cross-build, debug-off/enabled smoke and runtime auth/assets gates passed. Image `362dea1f…` (12,418,216 bytes, Go1.27.4, manifest `8619dd8b…`) was observed healthy. The configured RAW deadline `2026-12-01T20:10:19Z` expired without automatic renewal. The cutover changed only Compose image, raw deadline and tmpfs; all protected contents and recorded security fields/xattrs matched except exactly three forward read-atime advances, explicitly accepted by the technical owner for this cutover only. No state or atimes were restored. Auth, Authelia, routes and logging were unchanged.

The last human report remains `native_library_unsupported_response` / `catalog_schema` / `success_false`; cause is unknown and no fresh raw result is reported. Capture is not a discovery fix. No production capture, provider action or logs were read by rollout. See [operations](OPERATIONS.md#temporary-catalog-diagnostics) for the secrets, consent, expiry and read-only filter boundary, and [deployment](DEPLOYMENT.md) for the accepted receipt.

## Historical Amazon document chooser acceptance and rollout

Focused source review #7 closed with no findings. Independent execution #3 passed 143 top-level tests and 344 subtests in normal and race runs, vet, module verification, static amd64/arm64 builds, seven JavaScript syntax checks, five Node suites and synthetic cross-site TLS OIDC integration with the current UI/backend. Local execution used Go1.27.3-X:nodwarf5. The stable 101-file inventory and 35-input manifest `415dfa65…` matched the packaging receipt. The Go1.27.4 image `118a665d…` passed isolated network-none smoke and was deployed healthy at 12,324,008 bytes. The image-only cutover preserved protected contents and security metadata including atimes, with zero advances; auth, Authelia and routes remained unchanged. See [deployment](DEPLOYMENT.md).

A subsequent human explicit Load failed with “Library read failed. This is a load failure, not an empty library.” At that point no safe code, HTTP status or stage had been supplied; the subsequent safe code is recorded above. No provider reproduction, credential or raw-response inspection or automatic rollback occurred. The reason is unknown; do not infer expiry or re-register. Healthy deployment and synthetic tests do not establish live discovery compatibility; the source-inferred chain remains unverified.

## Historical manual native PDOC probe acceptance

**Deployment follow-through at that milestone:** accepted image5120d623… was active/healthy on Artemis,12,262,568bytes/Go1.27.4, exact33-input source receipt. Private HTTPS/health/assets/new form/OIDCmetadata/unauth probe401/existingAPI401/issuerredirect/securecookie/PKCE/public404/oneapp/noports/compose-only passed. No authenticated native read or provider operation was performed. A strict first-cutover guard detected only two startup-read atime advances (encrypted tenant credentials and registry) and rolled back image/Compose. After scoped owner authorization, retry from fresh baseline had no further protected content/metadata differences. Across the whole operation, all contents/inodes/UID/GID/modes/sizes/mtime/ctime and provider/config/key data were unchanged; do not call the initial two atime advances a whole-operation metadata equality. No data or atimes were restored. Private rollout evidence: maintenance/kindlesyncer/native-probe-build.qLWwSXnL/rollout-retry-one. Real authorization/market/book support remains unverified until the user's explicit probe.

Independent fresh execution passed127 top-level tests+321 subtests in normal and race suites,9 tested packages/2 without tests, vet, module verification, static stripped amd64+arm64, six JavaScript syntax checks and all four Node suites. Source snapshot93 files stayed unchanged; the only worktree-status addition was the Lead's new documentation. Independent33-input production manifest a955fcc2b9cd58f625a56a6dcc4cc35c44191d0ef3fd4cd592a99305e54b11a7 is byte-identical to the packaging manifest and actual remote hash receipt.

Additional scratch race tests performed real saveNative/Disconnect plus successful HTTP registration completion and HTTP DELETE while a fake read was held: persisted vault reload confirmed changes, old responses became409 native_credentials_changed with no old location/secret, sessions remained valid. Actual Chromium/TLS mock OIDC+current UI/API rendered an exact huge-string location, sent explicit Origin/CSRF POSTs only, preserved SSO on provider401/403→502, rejected B's missing credentials without invoking A's reader, and hid A's revoked-session401 after genuine B rotation/revalidation.320px wrapping/no storage and full actual-handler stale-body/error/finally matrices passed. No actual account/provider/registration requests or repo edits were performed by validation.

Focused library/API/UI review closed with no remaining findings; a pre-release Client value-formatting redaction gap was fixed with value receivers and pointer/value marker regressions. This is not a comprehensive security guarantee. Image5120d623… (12,262,568 bytes, actualGo1.27.4) separately passed static scratch/CA/no-shell and hardened network-none dummy-legacy smoke; all exact temporary containers/context removed. No production update occurred during that packaging gate. Deployment is recorded separately in DEPLOYMENT.md. Real native authorization, PDOC/DE/EBOK compatibility, locator conversion and sync are not established by these mocks. Evidence: /tmp/kindlesyncer-native-acceptance/SUMMARY.md and private maintenance/kindlesyncer/native-probe-build.qLWwSXnL.

## Deployed Authelia callback-scope regression fix

The first human callback exposed a fixture gap: actual singleton code/iss/scope/state was rejected by the strict query allowlist before token exchange. Sanitized remote key-name/status evidence confirmed this; no callback value or code was collected/replayed. The handler now allows singleton scope only as ignored metadata, with all previous bounds/duplicates/state/browser/issuer/PKCE/ID-token/rotation checks unchanged. The default TLS IdP fixture now includes iss+scope.

Full normal/race Go suites, vet, ten repeated connect/app runs, all Node files and actual Chromium TLS mock A→B→A passed again. New tests cover one verified exchange, scope omission, tampered scope without authority, replay, identical/different/decoded duplicates, unknown/malformed/oversized queries and pre-exchange failures with zero sessions/tenants/exchanges. Browser records show three production-shaped callbacks, exactly three mock exchanges and expected cookies/rotation/isolation. Focused read-only source review closed with no findings; red/green is producer-observed.

New31-input manifest d6400c990c907ea8aebc16925a4351ecb5839fb7a86b19c871e08de324fd3e9f differs in only production oidc.go. Artemis built/isolated-smoked/deployed image ddc7ee20154eb38533f4fa6822f04af08f29b3257bd1d51aee520f4cee73ea28,12,229,800 bytes, Go1.27.4, static scratch/CA/no shell. Three temporary containers/context removed; app-only recreation healthy/restart0; private TLS/assets/metadata/API401/login redirect/cookies/PKCE/public404/oneapp/noports/compose-only passed. Only Compose image reference changed: all opaque legacy/tenant/config/key/secret/Authelia/routing contents+metadata equal. No IdP restart, real callback replay/token exchange/account/provider action. Fresh human login remains needed; legacy owner unset. Private evidence: maintenance/kindlesyncer/oidc-scope-build.4nKtF7yy; local regression evidence /tmp/ks-oidc-scope-fix.qOB8VA/SUMMARY.md. Root documentation diff hygiene passed after integration.

## Optional OIDC / per-user workspaces

Fresh independent execution passed **116 top-level tests +290 subtests** in normal and race suites, eight tested packages/two without tests, vet, module verification, static stripped amd64+arm64 builds and all UI handler/syntax tests. MVS resolves go-oidc/v3v3.16.0, oauth2v0.30.0 and patched go-jose/v4v4.1.9. Existing current govulncheck results were reused against identical module hashes: no Linux reachable/imported-package finding; one pre-existing Windows-only x/sys module finding is documented, not presented as a Linux issue.

Real independent Chromium exercised the actual TLS backend/mock IdP on cross-site localhost/127.0.0.1 origins. Three signed A→B→A callbacks carried the Lax flow cookie and withheld the Strict app cookie; mock token endpoints checked PKCE and client authentication, rotation revoked the old session with401, mappings stayed isolated/persisted and logout cleared data/storage. Extended real-engine fixtures passed mapping invalid/empty/503→GET reconciliation with no automatic retry, stale A success/401/503 after B revalidation, malicious identity-as-text,320px layout, keyboard/focus, legacy login and fail-closed metadata. Revalidation events in that extended fixture are synthetic; actual OIDC navigation in the TLS fixture is browser-driven. Neither is live Authelia acceptance.

All83 selected source/module/UI/CI/Docker/deploy inputs stayed unchanged during independent execution. A trailing blank CSS line caused the initial diff hygiene failure; the parent removed only that blank line and git diff --check then passed. The isolated build reverified every accepted input and reconstructed the old CSS hash to prove the sole EOF-only change. Focused independent backend/UI source review subsequently CLOSED with no confirmed blockers; it is scoped feedback, not a comprehensive security guarantee. A preliminary redirect concern was disproved by existing HTTPS redirect validation and was not treated as a source defect.

Because the local Docker daemon was unavailable, an eligible executor built on Artemis in a private off-folder context, without touching production. All31 production receipt hashes matched; actual builder and binary Go1.27.4. Candidate image474ec56d8d84884ca2ecc4b1173079291ec5f693a5c9f331a096750dddfc5809 is12,229,800 bytes, scratch/static with CA roots and no shell/package manager. A network-none dummy-token/nonroot/read-only/tmpfs-only legacy container passed bounded health checks; all temporary containers/context were removed. This is not an OIDC-enabled production smoke. actionlint was unavailable and not claimed as rerun.

After these code/image gates, user-authorized activation installed that exact candidate on Artemis and added the confidential client to existing Authelia4.39.28. Installed-version config validation, CA-verified issuer discovery/portal, private HTTPS/assets/API401/legacy-login401, state/nonce/S256 issuer302, secureLaxflowcookie and IdP303-to-login checks passed before and after controlled restart. Real Chromium verified TLS/SSO UI without logging in. Shared unrelated IdP settings/clients/keys/policies were preserved, original legacy DB/vault/key/config contents+metadata equal and admin secret unchanged; new private secret/expected auth settings were added. No principal, user token exchange, Amazon/kosync request or native registration occurred. One app/no relay/no ports/public404/compose-only remain. Legacy owner is unset; actual human MFA/login and explicit verified-subject owner decision remain, not automatic first-login inheritance. No Git push was performed. Evidence: /tmp/kindlesyncer-independent-validation/SUMMARY.md and private Artemis maintenance/kindlesyncer/oidc-image-verification.zKpKb7sY. See AUTHENTICATION.md for configuration and limitations.

## Endpoint-specific InvalidToken extension

Independent98 top-level+254 subtests, full race/vet/format/static build and20 focused repetitions passed. Only exact InvalidToken at response.error.code maps to amazon_invalid_token. Wrong paths/case/whitespace/variants/conflicts fail closed; raw upstream text/value cannot cross typed-error/logging boundaries. Global JSON duplicate/depth/body guards remain intact. Public guidance remains generic, with no expiry diagnosis.

Fresh25-file image build matched all69 accepted inputs. Runtime HTTPS/assets/login/session/CSRF/logout/public404/internalhealth, one app/no relay/no ports and controlled restart passed. Protected opaque state contents+metadata and Compose/config/route/network were unchanged; vault not rewritten. Exact staging cleanup passed. Image204a8e659c425c7b49520681e83f94efd5da949f9938f09180bef6b9f6f650d2,10,947,776 bytes. No provider or registration transactions occurred. This does not establish earlier400 cause or DE live acceptance.

## Bounded upstream rejection reasons

The non200 diagnostics candidate adds in-memory parsing of at most16KiB, retaining only seven exact standard OAuth error values from fixed schema paths. These are not claimed to be documented private-registration codes; unrecognized reasons remain unknown. Free-text messages/bodies/identifiers are never retained or logged. Numeric upstream status, local category and remote-device warning remain intact even when parsing fails.

The initial candidate was **rejected**, despite passing its suite: independent probes found duplicate keys in ignored nested objects/arrays did not fail closed. The corrected snapshot detects decoded duplicate keys throughout all objects and arrays, with128-level depth and16KiB bounds. Original failing fixtures, escaped duplicates and independent128/129 depth probes passed20 repetitions. Fresh final independent results: **97 top-level tests +237 subtests**, full race/vet/format,20 registration/connect repetitions and stripped static amd64 build; all input hashes matched. Only corrected registration.go/test changed versus the rejected snapshot. UI/profiles/vault/topology/build/modules are unchanged and their prior adequate evidence reused.

The stale pre-fix image was not promoted. A fresh corrected rebuild matched all69 accepted inputs and25 production transfer files. Image99227e4d9bf98945e034747b7bbff3a1099ab781180635e0339cd305517130d3,10,947,776 bytes, passed actual HTTPS/assets/login/session/CSRF/logout/public404/internalhealth and restart acceptance. One app/no relay/no host ports and compose-only layout remain. Protected state contents+metadata and Compose/config/route/network stayed unchanged; vault not rewritten. Both exact build contexts and the verified unused stale image were removed. No provider/registration request was made. No real credentials, account actions or live response were used. This cannot recover the historical400 reason or prove a new Amazon attempt will succeed.

## US/DE registration profiles

Fresh independent acceptance passed **93 top-level tests +227 subtests**, full race/vet/format checks,20 repetitions of registration/connect tests, JS syntax/status and actual registration-handler tests, and stripped static amd64 build. The complete pinned Flyleaf German profile is consistent across sign-in/landing/marketplace/association/endpoint/cookie domain. Closed profiles are transaction-bound; unknown selections and cross-locale URLs fail before exchange. The UI defaults to Germany, checks the returned profile/host/path, clears old transaction state on selection changes and rejects late stale responses.

Legacy package Begin() and omitted API marketplace remain US. Native credentials carry only a closed marketplace identifier inside the existing vault envelope. Missing legacy field normalizes to US in memory **without rewriting the file**; v1/AAD compatibility, nonmutation, DE round-trip and unknown-profile load/save refusal passed. Safe logging, replay/expiry/consent/URL/redirect/DER limits remain intact; topology and modules are unchanged. All inventoried code/UI/module/deploy inputs stayed unchanged during validation. No real browser visual check or Amazon request was performed.

The image update subsequently passed actual trusted HTTPS/UI/assets/login/session/CSRF/logout/public404 checks before and after restart. Exactly one bridge-only app remains, no relay or published ports; Compose/config/shared route unchanged. Complete persistent contents+metadata were preserved, including an unchanged native vault. Existing status reports marketplace=us under legacy in-memory interpretation—not DE registration success. All25 production inputs matched acceptance, and exact staging cleanup passed. Then-current image sha256:565c10904a4dfb17e0ad9826da5320ccf08734d913e27c6c16346f89d8afa356,10,935,488 bytes. No provider requests or registration START/COMPLETE actions occurred. This is not live German registration acceptance or a diagnosis of the earlier400; no automatic retry.

## Direct bridge and safe registration logging

Fresh independent combined validation passed **83 top-level tests +190 subtests**, full race/vet/format checks, JavaScript syntax/status-copy tests, **9 scoped route-helper tests**, static amd64 build/help and Docker Compose normalization. The model has exactly one app service on the external Traefik bridge with a unique alias, no relay/build/ports/host networking, and unchanged container hardening. Loopback remains the default; opt-in IPv4 wildcard additionally requires valid explicit HTTPS origin, including programmatic server construction. Shared bridge attachment is not isolation from its other containers; authentication remains mandatory.

Focused review verified closed log event/code allowlists and numeric statuses, one outcome per handler invocation, no raw request/credential/error content, and success only after encrypted storage. Earlier router/auth/CSRF rejections occur before this handler logger; GET polling stays silent. UI completion and restored-status paths now explain that credentials are saved but native progress reading is not implemented and Cloud Reader is separate. Protocol, vault and modules are unchanged.

Migration/helper tests verify scoped owned-block edits, private-only routing, alias ownership, concurrent-edit refusal, exact route rollback and unrelated-content preservation. Rollback must separately restore external app config plus Compose/image/scoped route while stopped—never replace user DB/vault/key/admin state. All code/UI/deploy/build/module before-after hashes matched. Remote cutover subsequently passed: exactly one healthy app on the direct Traefik bridge, relay container removed, no host networking/published ports/host18080/18081 listeners, compose-only project folder and manifest-scoped temporary-build cleanup. Trusted HTTPS/login/session/CSRF/logout/new-copy/public404 passed before and after restart; full real DB/vault/key/admin contents and metadata were unchanged. No provider requests or registration START/COMPLETE actions occurred. Accepted image sha256:4c60eb71f4d2221b5a71e8fee2c306bdea5f265ceb6caa9be7ed037397e4089f,10,919,104 bytes. See DEPLOYMENT.md for exact identities, private evidence and config+Compose+image+scoped-route rollback requirements.

## Registration diagnostic/DER compatibility patch

The first patch snapshot **failed** independent normal/race validation: the PKCS#8 parser accepted trailing DER because Go's parser can ignore ASN.1 remainder. The original random-padding-sensitive fixture was replaced with deterministic named DER mutations. Review also required anchored single-PEM parsing and remote-device warnings for ambiguous HTTP failures.

The fixed snapshot passed fresh independent `go test -count=1 -json ./...`: **70 top-level tests +155 subtests**, eight tested packages, no failures/skips. Fresh race, vet, gofmt, stripped CGO-disabled amd64 build/help/credential-free health smoke and **100 repetitions** of registration/connect tests passed. Valid PEM/CRLF/base64DER PKCS#1/PKCS#8 are accepted; concatenated/trailing DER, malformed leading or multiple PEM blocks, oversized/non-RSA inputs are rejected. Typed error redaction, replay/CSRF, storage failure and HTTP503/error-envelope warnings passed. Closure review verified all three findings resolved, without live Amazon calls. All inventoried Go/module inputs were byte-identical throughout final independent validation.

This establishes local correctness, not the cause of the original user's failure or Amazon acceptance. Remote patch deployment and compose-only migration subsequently passed actual acceptance. The project folder contains exactly compose.yaml; external state moved by same-filesystem rename with full metadata/content/identity preservation. Trusted HTTPS health/UI/login/session/CSRF/logout, Secure cookies, public404/directrelay403 and restart persistence passed. Synthetic invalid-URL registration completion returned400/code `registration_url_invalid` without an Amazon request. App image `sha256:dc9e4ac0c6b50f61903be1ed584a28b04435955764691b03f6b3489642d6d1e7` is healthy, size10,910,912 bytes; temporary build staging was removed. No user authorization URL, code, cookie, token or private key was collected. See research/registration-failure.md for pinned protocol sources and hypotheses.

## Scratch image, CI definition and explicit HTTPS origin

**Independent integrated source validation passed** on Go1.27.3/Node26, Linuxamd64. Fresh `go test -count=1 -json ./...` passed **61 top-level tests plus66 subtests**, eight tested packages, no failures/skips. Fresh race tests (including config), vet, gofmt and both Node syntax/status checks passed. The earlier race failure during parallel config editing did not recur after integration.

Stripped `CGO_ENABLED=0` Linuxamd64 and Linuxarm64 binaries built successfully; both are static ELF files. Arm64 was cross-built, not executed. The amd64 binary's help and credential-free `--healthcheck-url` were exercised against a loopback fixture and an actual app. Unsafe URLs failed with sanitized errors.

A temporary actual-binary smoke proved explicit `KINDLESYNCER_PUBLIC_ORIGIN` allows intended HTTPS Host/Origin over HTTP loopback, emits Secure/HttpOnly/SameSiteStrict cookies, rejects wrong Host/Origin/scheme despite forged forwarded headers, enforces origin on logout, deletes cookies and invalidates sessions. Without configured origin, X-Forwarded headers cannot enable HTTPS-origin login. No provider calls, DNS lookup of the deployment hostname or token leakage occurred. Temporary harness/state processes were cleaned up. An initial harness assertion about negative cookie Max-Age was corrected to Go's correct serialized deletion value0; no application fix was needed.

`actionlint`1.7.7 was installed outside the repo and validated `.github/workflows/ci.yml` without diagnostics; module files unchanged. A separate read-only review found no concrete scratch-runtime, healthcheck or pipeline findings. Official action commit SHAs were verified by implementer. There is **no Git repository/remote configured**, so no GitHub run, push or GHCR publication is claimed.

Application sources, Dockerfile and workflow were unchanged during these checks. The deployment agent changed only its routing-helper artifact during validation; that helper and actual Docker/Traefik operation are separately accepted by remote deployment evidence, not by these source checks. Local Docker daemon is unavailable. Actual remote runtime acceptance subsequently passed, as recorded below and in DEPLOYMENT.md.

### Scratch image and local Traefik remote acceptance

Accepted source was built and deployed on Artemis with a verified scratch filesystem: static app binary, CA bundle, config/directories, no shell/wget/package manager. App image size19,436,637→10,894,528 bytes (~44% smaller); separate Nginx relay68,411,837 bytes is excluded from app-size claim. In-binary and Docker exec-form healthchecks passed; app/relay healthy with restart counts0.

Real CA-verifying HTTPS at **https://kindlesyncer.broe.me**, resolved privately to10.0.0.2, passed health/page/assets200; unauthenticated APIs401; invalid-login401; wrong/HTTP Origin403; valid-login/auth APIs200; missing-CSRF/wrong-Origin/cross-site mutation403; logout200 and revoked-session401. Secure/HttpOnly/SameSiteStrict cookies and forwarded-header independence verified. Same hostname on external-https8443 returned404, no public router. App listener remained127.0.0.1:18080; relay172.18.0.1:18081 accepted only Traefik172.18.0.10, direct other-source403. Shared configuration matched baseline plus exactly one owned local-only router and one service. Scoped helper install/idempotence/removal tests passed including byte-identical removal and rejection of public-entrypoint settings.

After app restart, HTTPS health/login and unchanged DB/key/admin environment were verified, with no provider calls/registration or saved provider credentials. No secrets printed; logs passed in-memory secret checks.30 transferred source/artifact files matched final hashes. See DEPLOYMENT.md for accepted immutable image/manifest identities and DNS requirements. The GitHub workflow remains a validated definition, not an executed GitHub run/publication; arm64 was cross-built but not run as a container.

## Web UI, credential vault and experimental registration

**Independent offline/browser validation passed.** Environment: Linux amd64, Go 1.27.3-X:nodwarf5, Node26.13.0, Chromium156.0.8078.79. No live account/provider calls. Separate container build/runtime acceptance subsequently passed on Artemis, as recorded below; it is not inferred from source tests.

Fresh commands passed:

```sh
go test -count=1 -json ./...
go test -race -count=1 ./...
go vet ./...
gofmt -l $(find cmd internal -name '*.go')
CGO_ENABLED=0 go build -mod=readonly -o /tmp/<validation-dir>/kindlesyncer ./cmd/kindlesyncer
/tmp/<validation-dir>/kindlesyncer --help
node --check internal/webui/assets/app.js
node internal/webui/status_test.js
sh -n deploy/bootstrap.sh
```

**53 top-level tests plus 35 subtests passed**, eight tested packages, no failures/skips. Security/correctness reviews of the backend and registration client reported no concrete findings; these are internal technical reviews, not external approval.

An actual-app Chromium/CDP smoke with isolated temporary configuration, no provider credentials and origin-restricted page requests verified login errors, successful token login without token echo, cleared inputs and empty browser storage; HttpOnly/SameSiteStrict cookie; CSRF rejection; session resume on reload; invalid form behavior; synthetic Cloud Reader save; versioned AES-GCM ciphertext independently decrypted with test-only key to verify stored values; mode0600 vault and no plaintext fake credentials; credential-free API responses; consent-gated native registration START only; safe generated Amazon link; logout/session invalidation; no browser runtime exceptions or external page requests. No Amazon login link was opened and no registration COMPLETE was submitted. Test state/secrets/profile were removed. Desktop and 360px screenshots were inspected by validator and Lead, with coherent layout and no horizontal overflow.

Prepared bootstrap and Compose configuration passed separate syntax/config tests using dummy credentials. Privileged ownership calls were simulated at preparation time; real permissions and runtime are checked only during remote deployment. The local Docker daemon is unavailable, so actual image building occurs on Artemis.

Application/build sources remained unchanged during validation; only Lead-owned STATUS.md changed. Remaining gates: authorized Amazon sign-in/registration acceptance and native signed-reader integration (not implemented), Cloud Reader/kosync live compatibility, and all existing mapping/progress-write gates. This milestone implements setup and an experimental registration transaction, not working bidirectional sync.

### Actual Artemis image/runtime acceptance

The deployment agent built the accepted source on Artemis and started the isolated Compose service. Actual checks passed: Docker health, HTML/CSS/JS200; unauthenticated API401; invalid-login401; valid token/session/bearer APIs200; missing-CSRF, wrong-Origin and cross-site mutations403; logout200 and expired logged-out session401; HttpOnly/SameSiteStrict cookies; secret-free API/log output. Listener was exactly `127.0.0.1:18080`, with UID10001, read-only root, tmpfs, dropped capabilities, no-new-privileges, restart-unless-stopped, no Traefik routing, private correctly owned persistence and a separate32-byte master key. Restart returned healthy with unchanged database contents, key and admin environment and successful login. Providers stayed unconfigured, books empty, no vault created, and no live account calls occurred.

Initial startup failed only because archive extraction made nonsecret config0600. After stopping the failed instance, correcting that file to0644 and rebuilding, startup and all acceptance checks passed with zero final restart count. No application source changes were needed. Transfer and final source hashes matched; the exact accepted image and manifest hashes are recorded in [DEPLOYMENT.md](DEPLOYMENT.md). No unrelated services were changed.

## Go rewrite: accepted

Validated on **Linux/amd64, Go 1.27.3-X:nodwarf5**. The original Python source and tests defined the behavior; the Go implementation was accepted after bounded internal reviews, fixes, closure reviews, and fresh independent execution. Python code, tests, bytecode and packaging were then removed.

### Fresh post-fix checks

The validator ran commands under `env -i`, retaining only PATH, HOME, Go cache/module paths and explicit settings. `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local` ensured cached dependencies and no toolchain downloads. No inherited provider credentials were available. All checks below passed:

```sh
go test -count=1 ./...
go test -json -count=1 ./...
go test -race -count=1 ./...
go vet ./...
gofmt -l $(find cmd internal -name '*.go' -type f)
go build -o /tmp/<validation-dir>/kindlesyncer ./cmd/kindlesyncer
CGO_ENABLED=0 go build -o /tmp/<validation-dir>/kindlesyncer-nocgo ./cmd/kindlesyncer
```

Both built binaries passed `--help`. The CGO-disabled Linux binary was statically linked. Formatting reported zero unformatted files.

**29 top-level tests passed; 45 passes including named subtests; no failed or skipped tests.** Top-level breakdown: Amazon 5, app 7, config 1, kosync 7, observer 9. `cmd/kindlesyncer` has no direct test files; app-level tests and built-binary checks exercise the CLI. Package-level “no test files” is not a skipped test.

### Offline integration smoke

A temporary CGO-disabled smoke program:

- Parsed the actual `config.example.json` and resolved all six credentials from a fake lookup.
- Ran one-shot CLI composition with injected read-only provider clients.
- Reopened persisted exact large-integer Kindle positions and successful-null kosync observations.
- Served a real ephemeral IPv4-loopback listener.
- Checked health 200, authenticated status/books 200, unauthenticated books 401, query-bearing books 404, valid JSON and `Cache-Control: no-store`.
- Shut down the server and removed all temporary source, database, binary and log artifacts.

Provider tests use synthetic transports or local TLS servers; no live Amazon or kosync requests occurred. A missing-credential invocation was also confirmed to fail with a sanitized error rather than attempting login.

### Review fixes and regression coverage

Two read-only reviewers compared separate scopes to the Python specification. All reported code findings were fixed and closure-verified:

- Exact Amazon JSON key lookup, including conflicting key casing.
- Form-feed/vertical-tab HTML challenge detection and provider-wide pause consequences.
- kosync empty-fragment URL normalization, nonempty progress records and write wire format.
- Real-client redirect rejection, self-signed certificate rejection, context cancellation and response-size limits.
- Literal SQLite paths containing `?`, `#`, `%` and URI-like prefixes; private creation and unchanged existing permissions.
- Compact ASCII observation sizing, Unicode/non-BMP/control boundaries and stale-value retention.
- Exact origin-form request targets; query/escaped/absolute targets and mapped-IPv6 hosts rejected.
- Poller start/stop/restart, cancellation, sanitized storage-failure recovery, removed-mapping pruning and normal-mode app shutdown.
- Synthetic legacy SQLite schema/data compatibility, without accessing a user's real database.

The remaining documentation finding (Amazon sync time accepts null/nonempty string/integer, not arbitrary float) was corrected. Reviews are internal technical feedback, not external approval.

### Post-retirement check

After removing the Python implementation and packaging, the Lead reran fresh `go test -count=1 ./...`, built `bin/kindlesyncer` with `CGO_ENABLED=0`, and executed its `--help`, all successfully in a cleared environment with offline dependencies. The executable is ignored by Git and needs neither Python nor CGO at runtime.

### Limitations and accepted differences

- Go >=1.24 is specified, but only the installed Go 1.27.3 toolchain was exercised.
- Context-driven shutdown is tested; subprocess OS-signal delivery and stalled-client timeout behavior were not independently demonstrated.
- Go's native numeric JSON formatting may differ from Python (`1.0` vs `1`), affecting values exactly at the 64KiB observation-size threshold. This is an explicitly accepted migration difference, not a claim of byte-identical serialization. Exact raw Kindle integer positions are preserved.
- Optional Python constructor-only knobs are not exposed by the Go API; see [GO_REWRITE.md](GO_REWRITE.md).
- Dependencies and source integrity were unchanged through final execution. Two documentation files changed under Lead ownership during validation; this was not a Go source change.
- No live provider compatibility or full bidirectional synchronization is established by this validation.

## Historical Python baseline

The retired Python implementation passed **33 offline tests** on CPython 3.14.9, Linux x86_64: Amazon 7, kosync 8, app 8, config 3, service 7. CLI help, configuration/compile/import checks and synthetic SQLite/loopback composition smoke also passed. Those results were the original baseline, not Go execution evidence. Old Python launch/test commands are intentionally no longer provided as current instructions.

## Outstanding live acceptance

- Authorized Cloud Reader session acquisition/expiry and reads in a specified marketplace.
- Real target kosync server and KOReader compatibility.
- Same-edition book identity and validated Kindle-position ↔ KOReader-locator conversion.
- Separately authorized Amazon write read-back and propagation to a second official client.
- Safe policy for backward movement, offline updates, loops, conflicts and ambiguous writes.

The observer has no Amazon write path and does not invoke kosync writes. Offline tests cannot establish live interoperability or turn the observer into a bidirectional bridge.
