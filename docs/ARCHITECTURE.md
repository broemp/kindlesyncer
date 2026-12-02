# Architecture and delivery decisions

For current message flows, observed behavior and sync blockers, start with the [sync protocol guide](SYNC_PROTOCOL.md). Historical milestone descriptions below do not supersede its current evidence.

## Optional OIDC tenant mode

Legacy mode remains the default single-admin composition. Optional OIDC mode uses a configured HTTPS confidential client with auth-code/S256, state/browser binding, nonce/signature/issuer/audience/azp/expiry checks and server-side sessions. Identity is exact issuer+subject, never email or proxy headers. Global legacy bearer/login access is disabled in OIDC mode; static assets/health/auth-mode metadata remain public, while tenant APIs require the verified session and mutations retain CSRF/Origin checks.

Each principal receives a Manager, SQLite observer, mappings, encrypted vault and background polling/backoff under <database>.users/<opaque-id>. Domain-separated HMAC derivations provide safe opaque identifiers and separate vault keys from the existing master key; no raw subject path or client-supplied tenant selector is accepted. Private registry and configured limits bound users, flows, sessions, books and aggregate provider concurrency. Jobs reopen at startup and continue after browser logout. First login never claims the existing legacy DB/vault: only an explicitly configured verified owner subject may reuse that state. Unassigned legacy state stays unopened; unsafe owner/issuer/key reassignment fails closed.

The one-container scratch/direct-private-Traefik topology is unchanged. OIDC is enabled on Artemis through the configured Authelia client, and the user confirmed live sign-in. Legacy data remains unassigned until explicit verified-subject ownership. See AUTHENTICATION.md, OIDC_BACKEND_CONTRACT.md and VALIDATION.md. The separate manual native PDOC read probe is experimental and explicitly invoked; authentication isolation does not implement automatic native polling, location conversion or bidirectional writes.

## Evidence and scope

The repository began empty. Two independent protocol investigations found a straightforward kosync HTTP interface, but no supported public Amazon reading-progress API. Private Cloud Reader read interfaces and a community candidate write interface exist. None has been tested with this project's accounts or devices.

See `research/amazon.md` and `research/kosync.md` for protocol evidence and Go adapter contracts. Source inspection is not live interoperability evidence.

## Decision 1: staged delivery, not fake synchronization

The requested end goal is bidirectional Amazon ↔ kosync progress synchronization. The first executable milestone is a **read-only observer**, not a completed sync bridge. It fetches positions separately for explicitly paired books, stores the most recent observations and exposes them via a local API and an embedded web UI.

Reasons:

- Amazon write behavior is not independently verified. HTTP success alone cannot prove device propagation.
- A Kindle position is not a KOReader XPointer. Percentage cannot substitute for a valid EPUB locator.
- kosync has last-write-wins behavior and no atomic compare-and-swap, so read-before-write cannot eliminate conflicts.

The adapter may expose a tested kosync write primitive, but the application will not invoke it. No Amazon write operation is shipped in the initial observer.

## Decision 2: separate Cloud Reader and experimental native registration

The legacy Cloud Reader reader uses existing cookie and device-session-token credentials; it does not collect Amazon passwords or bypass challenges. Its fixed US origin and private interface remain unverified live. This revision's UI offers native registration rather than new Cloud Reader cookie-paste setup; the legacy backend remains supported.

Optional native registration uses a PKCE Amazon sign-in URL and a user-pasted final Amazon URL, after explicit consent to create an account device. Its compatibility profile derives from Audible iPhone prior art, not a verified Kindle hardware identity. Native credentials are encrypted in the vault but are not Cloud Reader credentials; the separate manual native PDOC probe signs one candidate read with the saved token/key, but interoperability is not established until an actual user request succeeds. It does not poll or write automatically. The resulting state is `registered_unverified`. Token lifetimes and renewal are unknown; local deletion does not remotely revoke a device. No DRM handling, TLS proxy or challenge bypass is included.

## Decision 3: minimal service

- Go >=1.24; standard-library HTTP/JSON and the pure-Go `modernc.org/sqlite` dependency. No Python runtime or CGO is needed.
- Explicit JSON configuration for ASIN ↔ kosync document IDs. Existing environment provisioning remains supported; UI-managed credentials use an encrypted vault with a separate private 32-byte master-key file. Never put secrets in the checked-in example.
- SQLite holds only the latest per-book observation and its status, not an unlimited reading-history log. Stored data is private and requires filesystem protection.
- Background polling is sequential and bounded by transport timeouts. Never retry provider writes automatically.
- Loopback HTTP server with admin-token login, authenticated session or bearer access to observations, CSRF/origin protection for session mutations, and no permissive CORS. UI keeps session CSRF state in memory, not browser localStorage. Health reveals no account data.
- Both provider positions are preserved independently. No inferred equality, winner, percentage conversion or push.
- Configuration keys and the SQLite observations schema remain compatible with the Python observer. Stop the old process and back up the database before migration; never run dual writers.

## Execution ownership

The Go rewrite contracts are documented in `GO_REWRITE.md`; current UI, vault and registration integration passed independent offline and browser checks. Offline fixtures are not evidence of live provider interoperability. See VALIDATION.md for executed checks and remaining gates.

## Gates before bidirectional sync

1. Confirm private Cloud Reader read/auth behavior on an authorized account and a specified marketplace; record sanitized fixtures and tested versions.
2. Establish same-edition book matching and a validated Kindle-position ↔ KOReader-locator mapping. A KOReader-side resolver or mapping plugin may be necessary.
3. Separately authorize and verify Amazon writes using test books, read-back and a second official Kindle client; include backward movement and restoration.
4. Specify source-of-truth policy, clock handling, offline updates, restart behavior, loop prevention and ambiguous-write reconciliation.
5. Enable per-book opt-in writes only after these gates. Preserve a read-only mode.

## UI and deployment boundary

The UI presents connection status and paired observations without exporting stored secrets. Use loopback and an SSH tunnel or verified HTTPS for secret input. The Docker/Artemis arrangement is documented in [deployment documentation](../deploy/README.md); the scratch image and local-only Traefik HTTPS route passed real runtime acceptance at https://kindlesyncer.broe.me (see DEPLOYMENT.md). The app now connects directly to Traefik's external Docker bridge using a unique alias, with no published ports, host networking or relay. Loopback remains the standalone default. Explicit allow_container_network permits only IPv4 wildcard binding and additionally requires a valid configured HTTPS origin, including programmatic server construction. Other bridge-attached containers are not excluded by network isolation; authentication is still mandatory. Explicit configured HTTPS origin validates Host/Origin and Secure cookies without trusting forwarded headers; public/external routing is excluded. Current-feature offline/browser checks passed; authorized live Amazon/kosync checks remain pending.
