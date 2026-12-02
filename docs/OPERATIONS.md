# Experimental read-only observer

Background polling observes configured mappings only; an explicit manual native PDOC probe is separate. Neither path writes progress, converts positions, or infers that editions are equivalent. The private Amazon interfaces and adapter compatibility remain limited and experimental. UI connection management and optional experimental native registration are implemented and passed offline integration and browser validation. Cloud Reader uses an existing session cookie and device session token; credentials can expire or encounter challenges. The kosync URL must use HTTPS.

## Manual native progress check

Use the authenticated native-registration card's **Read native progress (experimental)** form with a PDOC document ASIN. It uses that user's saved credentials, without a new registration, exported secret, local setup or automatic polling. Read the exact location/provenance only; it is not a KOReader locator or sync. Requests are limited to one in-flight and one attempt per60 seconds; API deadline10 seconds. Provider authorization failures are domain502, not an SSO logout. Live authorization/market compatibility remains unverified until the user explicitly probes. See [probe guide](NATIVE_PROGRESS_PROBE.md) and [active image](DEPLOYMENT.md).

## Amazon document chooser

The [chooser guide](AMAZON_DOCUMENTS.md) describes the deployed explicit **Load Amazon documents** action and its API. It uses an optional saved native refresh token for ephemeral server-only website cookies, then requests an always-incomplete first PDOC batch. The deployed catalog was confirmed by the human in the UI and remains incomplete. Further provider or credential calls require authorization. Report only the full fixed code, stage and reason shown, not sensitive data, and do not repeatedly retry. One explicit 32-character native PDOC read succeeded; compatibility remains experimental and document-specific. Do not infer the cause or re-register. A missing refresh capability is a safe unavailable error. Confirmed saved mappings and manual ASIN entry remain alternatives; selection does not read progress. There is no Cloud Reader connection, automatic request, write, conversion or sync. Deployed commit `1bb8b0c…` includes the 10/32-character native probe. See [status](STATUS.md).

## Temporary catalog diagnostics

Redacted tracing is **default off** and covers only the explicit Amazon catalog action, not registration, progress, Cloud Reader, OIDC or KOSync. Its prior `KINDLESYNCER_AMAZON_DEBUG_UNTIL=2026-11-30T21:33:15Z` window expired and was not renewed. The deadline is UTC RFC3339 ending in `Z`, at most one hour ahead; invalid values reject startup and expired values disable tracing. Expiry is rechecked on every emission, including in-flight responses. There is no automatic probe, retry or re-registration.

Only with separate authorization, a future window would use a freshly calculated UTC deadline in Compose (for example 30 minutes ahead, never more than one hour) and the existing bounded logger. After the window, remove the environment setting at the next authorized app restart; expiry already stops emissions, so no forced restart is needed. The human can explicitly Load once; only a separately authorized owner should read filtered fixed `amazon_debug` records. Do not share sensitive payloads.

These are **bounded redacted summaries, not raw capture**: each catalog hop has structured request/response metadata, JSON structure and fixed error categories or lexical flags, with a random per-action correlation ID unrelated to identity. Records may still disclose timing, status, marketplace and structural indicators; lexical flags do not diagnose cause and privacy is not absolute. Arbitrary raw errors, headers, tokens, cookies, CSRF, ADP keys, serials, account/document IDs, titles, raw HTML and unknown field names are not recorded. Limits are 8 KiB per record and 64 KiB per action. Logs go to stdout; the existing Docker `json-file` rotation (`max-size=10m`, `max-file=3`) was unchanged. Expiry does **not** erase retained records, and size rotation is not a time-to-live.

### Consent-gated raw capture

The human explicitly approved raw capture after redacted diagnostics could not establish the cause. It is separate from the redacted logger and **contains secrets and private document metadata**. Startup defaults off; `KINDLESYNCER_AMAZON_RAW_DEBUG_UNTIL` must be UTC RFC3339 ending in `Z` and no more than 15 minutes ahead, or startup rejects it. The rollout configured `2026-12-01T20:10:19Z` at cutover `2026-12-01T19:55:49Z`. This absolute, nonrenewing window expired. The planned next rollout leaves the raw environment and mount off; future enablement requires separate authorization. No automatic renewal, request, retry or re-registration occurs. A human must freshly check the normally unchecked consent box and explicitly Load once; consent resets after use and session or native-credential boundaries. Unavailable capture returns `409 native_library_raw_capture_unavailable`.

Constructed HTTP headers and bodies and already-read response bytes, including credentials, HTML and document metadata, go only to random 0600 base64 JSONL files in the dedicated `/run/kindlesyncer-debug` tmpfs (16 MiB, 0700, UID/GID 10001, noexec/nosuid/nodev), not stdout, ordinary Docker logs, a public download, API or host data/disk. This is not wire-exact capture; truncation and read limits are marked. Budgets are 8 MiB per action, 16 MiB global, eight file creation attempts and 128 KiB header input. Independent expiry and shutdown attempt cleanup of tracked files only; OS errors or open kernel file descriptors can prevent complete cleanup. Tmpfs teardown is a backstop, not a physical-erasure guarantee.

**Conditional risk, accepted but not fixed:** the check/unlink sequence is not atomic. The verified runtime requires one static no-shell app, a private unshared tmpfs with no external same-UID writer, app-mutex-only namespace mutation, a nonmutating healthcheck and read-only operator access. If these conditions change, the closure no longer applies. This does not protect against privileged host or container compromise.

Any production capture reading requires separate authorization after a human action completes. A trusted read-only, PID-pinned archive must stream raw bytes directly into a filter, never terminal, disk or chat; verify the exact container, image and PID before and after. The metadata reader is best-effort, not proof of quiescence. Even bounded filtered root-error output after known-secret masking may contain account-specific information and remains sensitive. A synthetic live-tmpfs-to-filter gate passed; it is not a production provider result.

For the end-to-end message flows and current limitations, see [sync protocol guide](SYNC_PROTOCOL.md). The UI described is this revision's; an older running image may differ.

## Optional OIDC workspaces

For Authelia-compatible login and per-user credentials/mappings/observations/jobs, see [authentication setup](AUTHENTICATION.md) and [backend contract](OIDC_BACKEND_CONTRACT.md). Legacy remains the default; OIDC requires a verified configured issuer, confidential client/private secret file and explicit public origin/master key. Existing state is not assigned to first login: only an explicitly configured verified legacy-owner subject may reuse it. Do not switch modes or modify shared Authelia speculatively. Local logout does not end IdP SSO. Artemis is now configured for OIDC through https://auth.broe.me/client kindlesyncer; the old shared admin login/bearer path is disabled. Legacy data remains unassigned and preserved until explicit verified-subject ownership. Sign in with SSO+MFA first, and keep your session/subject private.

## Configuration and launch (legacy mode)

From the project root, copy `config.example.json` to `config.local.json`, restrict its permissions, and replace the example mapping with a valid 10-character ASIN and an existing kosync document ID. Set `KINDLESYNCER_API_TOKEN` and `KINDLESYNCER_MASTER_KEY_FILE` in a private service environment. The latter points to a separate private file containing exactly 32 random raw bytes (not hex or base64); create it securely with mode 0600. Back up the key separately and securely: losing it makes vault credentials unreadable. Never commit secrets. Existing environment provisioning remains supported using the names configured in the JSON file:

- `KINDLESYNCER_API_TOKEN`: strong random printable ASCII bearer token.
- `KINDLESYNCER_AMAZON_COOKIE`: manually supplied Amazon session cookie.
- `KINDLESYNCER_AMAZON_TOKEN`: manually supplied Amazon device session token.
- `KINDLESYNCER_KOSYNC_URL`: HTTPS kosync base URL.
- `KINDLESYNCER_KOSYNC_USER`: kosync username.
- `KINDLESYNCER_KOSYNC_KEY`: kosync password key (sensitive, not the plaintext password).

If the configuration names different environment variables, set those names instead. Avoid exposing values in shell history, process arguments, logs, or shared environments. Build with Go 1.24 or later from the project root. SQLite uses the pure-Go `modernc.org/sqlite` dependency; the binary needs neither Python nor CGO. Current-feature offline/browser validation passed; see [VALIDATION.md](VALIDATION.md). Example setup and commands:

```sh
cp config.example.json config.local.json
chmod 600 config.local.json
# Edit config.local.json; securely provision the admin token and raw master-key file.
# Optionally provision provider credentials using the environment variables above.
go build -o bin/kindlesyncer ./cmd/kindlesyncer
bin/kindlesyncer --config config.local.json --once
bin/kindlesyncer --config config.local.json
```

The `--once` invocation performs one cycle, persists results and exits; the normal invocation polls immediately and then at the configured interval. Stop it with Ctrl-C; shutdown cancels ongoing work. A successful one-shot process does not imply every provider read succeeded: inspect stale flags through the API. The example host and port are used below; adjust them if configured differently:

```sh
curl --fail http://127.0.0.1:8765/health
curl --fail -H "Authorization: Bearer $KINDLESYNCER_API_TOKEN" http://127.0.0.1:8765/api/status
curl --fail -H "Authorization: Bearer $KINDLESYNCER_API_TOKEN" http://127.0.0.1:8765/api/books
```

Curl's expanded authorization argument may be visible to local process observers. Loopback is not a security boundary against other local users. The health endpoint is unauthenticated; status and books require a bearer token or authenticated UI session. Use the admin token to log in to the UI; it is not stored in browser localStorage. Use loopback with an SSH tunnel or verified HTTPS when entering secrets. The deployed Artemis UI is **https://kindlesyncer.broe.me**, through local Traefik only. Use local/split DNS10.0.0.200, which resolves the hostname to10.0.0.2; public DNS reaches an intentionally unrouted public ingress. The scratch app now joins Traefik's Docker bridge directly, with no relay, host networking, published ports or host18080/18081 listeners. Explicit container-network binding requires the valid configured HTTPS origin; standalone defaults remain loopback-only. See [verified deployment](DEPLOYMENT.md) and [local routing](../deploy/LOCAL_TRAEFIK.md) for accepted image, checks, DNS and token location. Plain HTTP loopback browser login is not supported with the configured HTTPS origin.

### Artemis compose-only layout

The remote service directory `/mnt/apps/v2/services/kindlesyncer` contains only `compose.yaml` and uses prebuilt images. All mounts live under `/mnt/apps/v2/state/kindlesyncer`: `admin.env`, `data/`, `secrets/master.key` and `config/`. The admin token did not change; only its host file moved to `admin.env`. Maintenance/rollback artifacts are outside the service directory under `/mnt/apps/v2/maintenance/kindlesyncer`. Do not rerun bootstrap or build/source-copy into the production Compose directory. See DEPLOYMENT.md for preservation and verified migration checks.

### Reverse-proxy origin

For a trusted HTTPS-terminating proxy, set `KINDLESYNCER_PUBLIC_ORIGIN` to the exact browser origin, e.g. `https://kindlesyncer.broe.me`. The app requires matching request Host and browser Origin and emits Secure cookies; it never infers trust from X-Forwarded headers. The name denotes the browser-facing origin, not permission to expose it publicly. The Artemis Compose configuration sets the verified local origin. Leave unset for standalone loopback-only development. Healthcheck/bearer diagnostics remain usable over loopback.

## Connection setup and registration

In this revision's Connections UI, use native Kindle device registration and connect KOSync with its HTTPS URL, username and password or reusable key. Save and Test are separate actions. Existing Cloud Reader credentials and backend compatibility remain supported, but the redesigned UI does not offer new cookie-paste setup. The legacy Amazon connection test requires a 10-character ASIN. Connect, test and disconnect take effect without restarting. Disconnect removes local credentials, not the provider account or remote session. The vault encrypts saved credentials; protect it and its separate master key, and do not export secrets into logs or browser storage.

Optional experimental native registration is independent of Cloud Reader: explicitly choose Amazon.de Germany or Amazon.com US, consent to creation of an Amazon account device, open the generated regional sign-in URL, and paste the final URL back into the UI, never your password. The UI defaults to Germany for the current German user; existing API clients omitting `marketplace` retain US behavior. Only closed `de`/`us` profiles are supported. The pasted landing host must match the original selection (`www.amazon.de` or `www.amazon.com`, exact HTTPS `/ap/maplanding`). Changing the selector clears pending UI state and requires a fresh Start; do not combine URLs or reuse a consumed transaction. Amazon handles challenges and MFA. Successful registration means device credentials were saved encrypted, reported using the existing `registered_unverified` state. A manual experimental native PDOC read probe is available separately; registration itself does not verify it. Automatic native polling, locator conversion and sync writes are not implemented. Cloud Reader remains separate and is not connected by registration. The compatibility profile derives from Audible iPhone prior art, not verified Kindle hardware. Token lifetimes are unknown; no automatic renewal is promised. Deleting registration is local only; use Amazon account device management for remote removal. Do not perform live registration without explicit authorization. Regional support follows the complete pinned Flyleaf constants, not mixed Audible marketplace IDs; it is not evidence that region caused an earlier HTTP400 or that the German profile is accepted live. Do not retry automatically.

Native marketplace is stored inside the existing encrypted vault. Legacy records without it are interpreted as US without rewriting credentials on load; unknown nonempty profiles fail closed rather than selecting a network endpoint. Envelope version/AAD and credential material are unchanged. Status may show only the safe `us`/`de` enum. A source/image update must preserve the existing private vault and key; no account operation is part of this compatibility change.

### Registration outcome logs

Standard application logs include concise `event=registration_start`, `event=registration_complete` and `event=registration_delete` outcomes. Only allowlisted local failure/outcome codes and numeric HTTP statuses are recorded; a zero status means unavailable, not HTTP success. Shared JSON-decoder rejections log `code=registration_request_invalid http_status=0` without intercepting or changing the decoder's HTTP response. Successful completion records explicitly include `credentials_saved=true native_progress_supported=false`, meaning local encrypted storage succeeded, not that native progress can be read. Storage/session/replay failures do not emit a credential-save success. Connection/status/session polling is not logged by registration. No raw errors, bodies, URLs, identifiers, authorization codes, cookies, tokens or keys are logged. Do not enable body/header dumps to troubleshoot registration. Ambiguous failures may follow remote device creation: check Amazon account device management before retrying; there is no automatic registration retry.

## State and privacy

The Go configuration keys and SQLite observations schema remain compatible with the retired Python observer, without conversion; synthetic legacy-state tests pass. Before migrating, stop the old process and make a consistent backup of the database and any necessary sidecars. Never run old and new processes as dual writers to the same database. Go preserves numeric values but may format JSON floats differently (for example `1.0` as `1`); this can change whether an observation exactly at the 64KiB limit is accepted. Ordinary configuration and stored observations require no schema conversion. Protect and verify the backup; test migration compatibility separately with synthetic data, not a live database.

SQLite state contains reading observations, mappings and potentially device data. The process creates missing state directories and files with private permissions; it does not tighten permissions on existing directories or files. Place the database in a private directory and check its existing permissions. Protect backups, including any SQLite journal/WAL sidecars, as sensitive data; make consistent backups while the service is stopped or using SQLite's backup facilities. After stopping the service, delete the database and any sidecars when no longer needed. Credentials are not intentionally stored in the database.

Each source is independently marked stale on failure, retaining its last successful value and timestamp. An empty kosync result is a successful null observation. Polls are sequential and do not overlap. Network, transient and rate-limit failures trigger a provider-wide cooldown across all books, starting at 60 seconds and doubling to at most 3600 seconds; a successful read resets that provider's backoff. Retries occur only on a subsequent scheduled poll. Amazon authentication failures or challenges, and kosync authentication failures, pause the affected provider; resolve the challenge and reconnect through the UI to reset the affected provider without restarting. The other provider continues. Cooldown and pause state is in memory, so restarting or repeatedly running `--once` clears it; avoid repeatedly restarting against a failing provider. Other failures mark the affected observation stale without this cooldown. Provider failures are not printed, and generic stale indicators do not distinguish these causes. Configuration permits up to 100 books and polling intervals of 30–86400 seconds. No position equivalence or synchronization is performed.
