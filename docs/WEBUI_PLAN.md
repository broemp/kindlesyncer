# Web UI, connection setup and Artemis deployment

## Objective

Implement a small self-hosted web interface, persistent connection management, a Docker image, and deployment to Artemis. Preserve read-only provider observation: setup/registration does not enable reading-progress writes or solve locator conversion.

Automatic native Amazon registration is under implementation-grade research. Do not label manual cookie import as native device registration or claim a verified login lifecycle. Native-device credentials are not interchangeable with Cloud Reader sessions. No Amazon password collection, MFA interception, browser-cookie scraping or challenge bypass.

## Parallel ownership

- Lead: architecture, integration acceptance, status, final docs coordination.
- Backend: connection/session management, encrypted credential store, setup API and app/config/server integration.
- UI: embedded static HTML/CSS/JS only, consumes API contract below.
- Researcher: native login/registration protocol and callback feasibility.
- Deployment specialist: Artemis discovery, then bounded authorized build/deploy after acceptance.

## UI/backend contract

Go `internal/webui` package exports `func Handler() http.Handler` serving exact `/`, `/assets/app.css`, `/assets/app.js` via go:embed. No external CDN/fonts/scripts. Backend handles headers/auth/API and delegates public assets to Handler. Login screen is public; reading data and connection mutations require authenticated session or existing API bearer token.

- `POST /api/login` JSON `{ "token": "<admin API token>" }`: validates admin token constant-time, sets HttpOnly SameSite=Strict session cookie, returns `{ "csrf_token":"..." }`. UI keeps CSRF only in memory, never persistent browser storage; never store admin token.
- `GET /api/session`: authenticated, returns `{ "csrf_token":"..." }` to resume UI without retaining token.
- `DELETE /api/session`: authenticated and CSRF-protected; ends session, clears cookie.
- `GET /api/status` and `/api/books`: existing response shapes, accept cookie session as well as bearer.
- `GET /api/connections`: `{ "amazon": { "state":"not_configured|configured|connected|needs_reauth|challenge|cooldown", "message":"sanitized text", "mode":"cloud_reader" }, "kosync": { "state":"...", "message":"..." }, "registration": { "available":false, "message":"..." } }`. No credentials, private keys, cookies or raw provider response in responses.
- `PUT /api/connections/amazon` JSON `{ "cookie":"...", "device_session_token":"..." }`: persist encrypted Cloud Reader credentials, reset provider pause/cooldown, return sanitized connection status. Token may initially be supplied manually; acquiring it from cookies may be added if researched. Never accept Amazon password.
- `POST /api/connections/amazon/test` JSON `{ "asin":"10chars" }`: authorized read verifies connection, persists only status (normal observer handles reading values); no fabricated success. If no book chosen UI asks for an ASIN. No token TTL countdown.
- `DELETE /api/connections/amazon`: remove local credentials and pause reads. Explicitly does not revoke Amazon-side session/device.
- `PUT /api/connections/kosync` JSON `{ "url":"https://...", "username":"...", "password":"..." }` OR `{ "url":"...", "username":"...", "key":"..." }`: password converted immediately to kosync MD5 reusable key, not retained. Validated HTTPS URL, no internal arbitrary proxy fetching other than explicit admin-supplied kosync integration.
- `POST /api/connections/kosync/test` JSON `{}`: verify auth (not registration), update status.
- `DELETE /api/connections/kosync`: remove local credentials, not account.

Mutation requests use JSON, exact origin-form paths, a session CSRF token in `X-CSRF-Token`, and same-origin validation (Origin when browser sends it; reject cross-site fetch metadata). Session cookies are not sent to other origins. UI uses same-origin fetch, no innerHTML with provider data, clear input secrets after saving. Bearer clients may use their explicit Authorization header without cookie CSRF. Request bodies bounded; safe errors; no permissive CORS.

Admin API token remains bootstrap secret (`KINDLESYNCER_API_TOKEN`). Credential encryption key is a separate 32-byte random key loaded from `KINDLESYNCER_MASTER_KEY_FILE` (or a documented equivalent); deployment creates a 0600 file outside application credential state. AES-GCM with fresh nonces, versioned envelope, atomic private file replacement, no secret logs or GET export. Do not silently fall back to plaintext. Empty provider credentials must not prevent initial web UI startup; old environment provisioning remains supported. Secret input requires loopback/tunnel or HTTPS.

## Presentation

A polished restrained reading desk: warm off-white background, deep ink typography, subtle green accents, compact dashboard with Amazon/kosync connection cards, explicit read-only badge, book observations side by side, clear empty/error/loading states, accessible login/connect/test/disconnect forms, and clear 'manual Cloud Reader session' wording where applicable. Responsive at 360px. No fake books or connection successes. Minimal motion, reduced-motion support, visible focus, labels, status live regions, no external network assets.

## Container and deployment

Linux host-network container binds application only to host `127.0.0.1:8765` (or an unused documented port), accessed by SSH tunnel unless existing verified TLS proxy routing is explicitly configured. No plaintext credential form exposed to LAN/public network. Non-root runtime, pure-Go build, CA roots, persistent private data, separate master key, healthcheck, restart policy, no Docker socket mount. Local Docker daemon is unavailable, so build may run on Artemis after SSH and runtime discovery. Do not replace unrelated services or invent domains/TLS credentials.

Acceptance: offline unit/integration/race/vet checks, session/CSRF/secret-store tests, real built-image health and login/API checks, inspect listener/volume/restart behavior on Artemis, record actual access URL/tunnel and limitations. No live Amazon login/registration without user interaction and credentials.
