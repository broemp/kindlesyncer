# OIDC and per-user state: implementation contract

## Approved objective

Add optional Authelia-compatible OpenID Connect login to the existing one-container observer. Every authenticated user owns separate Amazon/kosync/native credentials, book mappings, observation database, provider status/backoff and background work. This does not implement native Kindle progress reading or bidirectional writes. Keep the current direct private Traefik bridge, scratch image and compose-only production folder.

## Identity and authentication

- Explicit auth modes: legacy (default, compatible current admin/session behavior) and oidc. OIDC mode rejects legacy admin-token login and global bearer access; neither is an alternate path to tenant data.
- Trust exactly one configured HTTPS issuer, not headers or user-provided discovery URLs. Identity is the exact verified issuer+subject pair, never email or display name.
- Use vetted go-oidc/oauth2 dependencies, authorization code + S256 PKCE, independent random state and nonce, fixed PUBLIC_ORIGIN-derived `/auth/oidc/callback`, and confidential client authentication. Research baseline: go-oidc/v3 v3.16.0 and x/oauth2 v0.30.0, subject to compatible-version/advisory verification.
- Validate signature, issuer, audience, expiry, nonempty subject, nonce and authorized party (azp when present; required and equal client ID for multiple audiences). Do not disable verification or infer identity from access tokens/forwarded headers.
- Single-use expiring login state is browser-bound with a Secure/HttpOnly/SameSite=Lax flow cookie. Application sessions are fresh random server-side sessions, Secure/HttpOnly/SameSite=Strict with existing CSRF/Origin protections. Callback is GET/query; do not accept arbitrary return URLs.
- Provider tokens are discarded after login. No tokens/codes/secrets/callback query strings/claims or sensitive provider errors in logs. Local logout invalidates the app session and registration transactions, not Authelia's SSO session.
- Public health and static/auth-mode metadata disclose no user data. Unauthenticated API requests return401, not IdP HTML redirects. Only explicit login routes redirect to the provider.

## Tenant storage and background lifecycle

- Prefer separate SQLite database and encrypted vault per principal under a private users subtree beside the configured legacy database. Reuse the existing observer schema per database.
- Principal directory IDs must be safe opaque keyed derivations from issuer+subject, never raw claims/path fragments. Derive distinct per-tenant vault keys from the existing master key with domain separation; do not persist derived keys. Copying one user's vault into another tenant must fail to decrypt.
- No API accepts an arbitrary tenant ID/path/issuer/subject to select state. Request authorization chooses the tenant from the verified server-side session only. Forged identity headers, query/body fields and bearer tokens cannot switch users.
- Persist a private bounded registry sufficient to reopen tenant background jobs after restart; cap total provisioned/active users (default32, validated configurable maximum), sessions/flows/transactions, book count and aggregate provider concurrency (default4). Background polling must not depend on an open browser. Provisioning and mapping changes are serialized; shutdown stops pollers and closes DBs.
- Each user starts with empty mappings and connections. Never import global provider environment credentials or config.books into arbitrary users. In OIDC mode a global API token is not required or usable.
- Keep polling read-only, provider backoff per tenant and existing network/credential redaction policies.

## Existing single-user state

Existing database, vault, credentials, master key, configuration and permissions are preserved. **The first OIDC login must never claim legacy state.** Without explicit owner configuration, legacy state remains unassigned and untouched.

Support an explicit legacy-owner subject setting under the one configured issuer. Only that exact verified principal may access the existing legacy runtime/state; no owner means no tenant inherits it. Do not identify the owner by email or guess from first login. A configured owner may reuse existing paths/key/schema rather than automatically move/re-encrypt state; new users use isolated derived-key stores. Document how an operator obtains their own subject privately after login and configures ownership. No live migration or auth-mode switch until provider setup and owner decision are available.

## Backend/UI contract

- Public `GET /api/auth`: mode (`legacy`/`oidc`), local login path `/auth/oidc/login` in OIDC mode, and mapping-management capability. No secret values.
- `GET /auth/oidc/login` begins login; `GET /auth/oidc/callback` consumes state and creates/rotates the correct user session, then redirects to a fixed local root.
- Existing authenticated `/api/session` retains CSRF response and adds safe own-user identity/mode as needed. Other users' identities are never exposed. Any issuer/subject display is for the current user only and must not be logged.
- Existing connection/registration/status/books routes are scoped to the same authenticated tenant. Registration session binding, invalidation and single-use behavior remain intact.
- Tenant mapping API: `GET /api/mappings` -> `{"books":[{"id":"my-book","asin":"B000000000","kosync_document":"DOCUMENT_ID"}]}`; `PUT /api/mappings` replaces the caller's list, using existing validation (unique IDs, max100, valid ASIN/document). Mutations require CSRF+Origin and atomic private persistence. No client-supplied DB paths or tenant identifiers. Legacy mode may expose GET but reject PUT if keeping static configuration semantics.
- Shared UI discovers auth mode, shows an OIDC sign-in button instead of admin-token form in OIDC mode, identifies the signed-in user safely, and provides mapping editing only when supported. Keep separate per-user connection controls and honest native-reader limitations.

## Acceptance and delivery

1. Backend implementation: auth configuration, mock-IdP tested OIDC flow, isolated runtimes/storage, mappings API, lifecycle and legacy compatibility. No UI/deploy activation yet.
2. UI implementation against the completed backend contract, docs and Authelia sample with placeholders/private client-secret file instructions.
3. Independent review of authentication and tenant boundaries; fresh full/race/vet/build plus browser/handler tests with two dummy users, swap/IDOR attempts, encrypted-vault swapping, separate mappings/jobs/backoff, restart persistence and legacy-owner/non-owner behavior. No real provider requests or actual credentials.
4. Production activation is a separate step requiring issuer/client registration/private secret file and an explicit legacy owner decision. Do not alter shared Authelia or switch auth modes speculatively.

OIDC config environment names: KINDLESYNCER_AUTH_MODE, KINDLESYNCER_OIDC_ISSUER, KINDLESYNCER_OIDC_CLIENT_ID, KINDLESYNCER_OIDC_CLIENT_SECRET_FILE and existing KINDLESYNCER_PUBLIC_ORIGIN. Additional bounded-resource/owner settings must be documented. Actual values and secrets never belong in source or chat.
