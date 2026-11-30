# Experimental read-only observer

The application observes configured mappings only; it does not write progress, convert positions, or infer that editions are equivalent. The private Amazon API and both adapters are unverified live. UI connection management and optional experimental native registration are implemented and passed offline integration and browser validation. Cloud Reader uses an existing session cookie and device session token; credentials can expire or encounter challenges. The kosync URL must use HTTPS.

## Optional OIDC workspaces

For Authelia-compatible login and per-user credentials/mappings/observations/jobs, see [authentication setup](AUTHENTICATION.md) and [backend contract](OIDC_BACKEND_CONTRACT.md). Legacy remains the default; OIDC requires a verified configured issuer, confidential client/private secret file and explicit public origin/master key. Existing state is not assigned to first login: only an explicitly configured verified legacy-owner subject may reuse it. Do not switch modes or modify shared Authelia speculatively. Local logout does not end IdP SSO. The OIDC feature has not been activated on production by this work.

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

In the UI, connect Cloud Reader with a manually supplied cookie and device session token, or connect kosync with its HTTPS URL, username and password or reusable key. Test each connection explicitly; the Amazon test requires a 10-character ASIN. Connect, test and disconnect take effect without restarting. Disconnect removes local credentials, not the provider account or remote session. The vault encrypts saved credentials; protect it and its separate master key, and do not export secrets into logs or browser storage.

Optional experimental native registration is independent of Cloud Reader: explicitly choose Amazon.de Germany or Amazon.com US, consent to creation of an Amazon account device, open the generated regional sign-in URL, and paste the final URL back into the UI, never your password. The UI defaults to Germany for the current German user; existing API clients omitting `marketplace` retain US behavior. Only closed `de`/`us` profiles are supported. The pasted landing host must match the original selection (`www.amazon.de` or `www.amazon.com`, exact HTTPS `/ap/maplanding`). Changing the selector clears pending UI state and requires a fresh Start; do not combine URLs or reuse a consumed transaction. Amazon handles challenges and MFA. Successful registration means device credentials were saved encrypted, reported using the existing `registered_unverified` state. Native progress reading is not implemented. Cloud Reader is separate and is not connected by registration. The compatibility profile derives from Audible iPhone prior art, not verified Kindle hardware. Token lifetimes are unknown; no automatic renewal is promised. Deleting registration is local only; use Amazon account device management for remote removal. Do not perform live registration without explicit authorization. Regional support follows the complete pinned Flyleaf constants, not mixed Audible marketplace IDs; it is not evidence that region caused an earlier HTTP400 or that the German profile is accepted live. Do not retry automatically.

Native marketplace is stored inside the existing encrypted vault. Legacy records without it are interpreted as US without rewriting credentials on load; unknown nonempty profiles fail closed rather than selecting a network endpoint. Envelope version/AAD and credential material are unchanged. Status may show only the safe `us`/`de` enum. A source/image update must preserve the existing private vault and key; no account operation is part of this compatibility change.

### Registration outcome logs

Standard application logs include concise `event=registration_start`, `event=registration_complete` and `event=registration_delete` outcomes. Only allowlisted local failure/outcome codes and numeric HTTP statuses are recorded; a zero status means unavailable, not HTTP success. Shared JSON-decoder rejections log `code=registration_request_invalid http_status=0` without intercepting or changing the decoder's HTTP response. Successful completion records explicitly include `credentials_saved=true native_progress_supported=false`, meaning local encrypted storage succeeded, not that native progress can be read. Storage/session/replay failures do not emit a credential-save success. Connection/status/session polling is not logged by registration. No raw errors, bodies, URLs, identifiers, authorization codes, cookies, tokens or keys are logged. Do not enable body/header dumps to troubleshoot registration. Ambiguous failures may follow remote device creation: check Amazon account device management before retrying; there is no automatic registration retry.

## State and privacy

The Go configuration keys and SQLite observations schema remain compatible with the retired Python observer, without conversion; synthetic legacy-state tests pass. Before migrating, stop the old process and make a consistent backup of the database and any necessary sidecars. Never run old and new processes as dual writers to the same database. Go preserves numeric values but may format JSON floats differently (for example `1.0` as `1`); this can change whether an observation exactly at the 64KiB limit is accepted. Ordinary configuration and stored observations require no schema conversion. Protect and verify the backup; test migration compatibility separately with synthetic data, not a live database.

SQLite state contains reading observations, mappings and potentially device data. The process creates missing state directories and files with private permissions; it does not tighten permissions on existing directories or files. Place the database in a private directory and check its existing permissions. Protect backups, including any SQLite journal/WAL sidecars, as sensitive data; make consistent backups while the service is stopped or using SQLite's backup facilities. After stopping the service, delete the database and any sidecars when no longer needed. Credentials are not intentionally stored in the database.

Each source is independently marked stale on failure, retaining its last successful value and timestamp. An empty kosync result is a successful null observation. Polls are sequential and do not overlap. Network, transient and rate-limit failures trigger a provider-wide cooldown across all books, starting at 60 seconds and doubling to at most 3600 seconds; a successful read resets that provider's backoff. Retries occur only on a subsequent scheduled poll. Amazon authentication failures or challenges, and kosync authentication failures, pause the affected provider; resolve the challenge and reconnect through the UI to reset the affected provider without restarting. The other provider continues. Cooldown and pause state is in memory, so restarting or repeatedly running `--once` clears it; avoid repeatedly restarting against a failing provider. Other failures mark the affected observation stale without this cooldown. Provider failures are not printed, and generic stale indicators do not distinguish these causes. Configuration permits up to 100 books and polling intervals of 30–86400 seconds. No position equivalence or synchronization is performed.
