# OIDC authentication and per-user state

> OIDC is now enabled on Artemis: https://kindlesyncer.broe.me uses issuer https://auth.broe.me and client kindlesyncer. The verified image and Authelia client are installed. The user has confirmed successful live SSO and device registration. Explicit legacy-owner assignment remains separate; old data is preserved and first login cannot claim it. Independent tests/browser/scoped review and deployment/restart checks passed.

## Callback interoperability and retrying

The deployed callback handler accepts Authelia's singleton `scope` field as ignored metadata; it never determines identity or grants permissions. The first live attempt exposed this previously over-strict allowlist; the fix now has production-shaped code/iss/scope/state TLS and browser regression coverage. All security checks, duplicate rejection and bounds remain. For a fresh attempt, navigate to **https://kindlesyncer.broe.me/** and choose **Sign in with SSO**. Do not reload/replay the failed callback URL: the controlled app restart invalidated its pending flow. No password, token, callback URL or subject should be posted in chat.

## What OIDC does—and does not do

OIDC authenticates users to KindleSyncer. Authelia is one compatible identity provider; it is not the store for Amazon/kosync credentials, and its login is separate from Amazon registration. The application must isolate each user's connections, mappings, observations and background jobs. Native Kindle progress reading and bidirectional writes remain unimplemented.

The identity key is exact issuer+subject. Email/display names are not unique identity keys and never grant legacy data ownership. Changing the provider's issuer, client/sector identifier or subject mapping may create different identities and needs an explicit migration plan.

## Auth modes

- `legacy` (default): existing single-admin token/session behavior.
- `oidc`: verified OIDC browser sessions only. The legacy global bearer/admin-login path is disabled, not an alternate administrative route into other users' state.

Provider tokens are discarded after login. Local logout clears the app session and pending native-registration transactions; it does **not** log the user out of Authelia. Existing app sessions have bounded lifetime; removing an IdP group is not instantaneous local-session revocation. Background connections need their own explicit disconnect/removal procedure.

## Application configuration

Installed Artemis application settings (secret values and owner subject are intentionally omitted):

```text
KINDLESYNCER_AUTH_MODE=oidc
KINDLESYNCER_PUBLIC_ORIGIN=https://kindlesyncer.broe.me
KINDLESYNCER_OIDC_ISSUER=https://auth.broe.me
KINDLESYNCER_OIDC_CLIENT_ID=kindlesyncer
KINDLESYNCER_OIDC_CLIENT_SECRET_FILE=/run/secrets/oidc-client-secret
# Optional: exact verified owner subject; leave unset to keep legacy state unassigned.
# KINDLESYNCER_OIDC_LEGACY_OWNER_SUBJECT=<PRIVATE_VERIFIED_SUBJECT>
KINDLESYNCER_MAX_USERS=32
KINDLESYNCER_PROVIDER_PARALLELISM=4
```

Issuer must be the actual configured HTTPS issuer. The callback is fixed from PUBLIC_ORIGIN:

```text
https://kindlesyncer.broe.me/auth/oidc/callback
```

Do not derive it from forwarded headers. Keep the current local-only Traefik443 route and public8443 exclusion. OIDC does not require a public application route, a relay, host networking or published app ports.

The secret file contains the **plaintext confidential-client secret** generated privately for this client—not Authelia's digest. Keep it0600 and readable only by the container identity UID10001 in a private0700 directory, mounted read-only at the configured path. Never include real values in source, chat, command arguments, screenshots or logs. The existing master key remains separate and must be preserved.

Production's service folder must still contain only compose.yaml. Add the explicit read-only secret-file bind to that existing file when enabling OIDC; do not place .env/client configuration/secret files or an override file beside it. Host-side secrets belong under `/mnt/apps/v2/state/kindlesyncer/secrets/`; the exact file must exist before a bind with create_host_path:false can start.

## Authelia client example

This is an addition to an **already configured** Authelia OIDC provider, not its complete signing-key/provider configuration. All values below are placeholders. Check the installed Authelia version's schema and documented secret-generation procedure before applying.

```yaml
identity_providers:
  oidc:
    clients:
      - client_id: 'kindlesyncer'
        client_name: 'KindleSyncer'
        client_secret: '<SUPPORTED_DIGEST_OF_THE_CLIENT_SECRET>'
        public: false
        authorization_policy: 'two_factor'
        redirect_uris:
          - 'https://kindlesyncer.broe.me/auth/oidc/callback'
        scopes:
          - 'openid'
        grant_types:
          - 'authorization_code'
        response_types:
          - 'code'
        response_modes:
          - 'query'
        require_pkce: true
        pkce_challenge_method: 'S256'
        token_endpoint_auth_method: 'client_secret_basic'
```

Use Authelia's supported digest (for example its documented pbkdf2-sha512 format) for the provider's client_secret; put the corresponding plaintext in the app's restricted file. They are different representations, not interchangeable.

`two_factor` is not a user/group allowlist. If admission should be restricted, configure an Authelia named OIDC policy with default deny and a two-factor rule for the intended group, then assign it to this client. No groups scope is required solely for IdP-side admission. Do not trust Remote-User or similar proxy headers as OIDC identities.

## Existing state and owner assignment

No first-login takeover is allowed. Without an explicit verified owner assignment, current legacy DB/vault/configuration remain unassigned and preserved; new users start empty. The operator must explicitly bind the existing legacy state to their verified subject under the configured issuer, never to email or first-login order. The explicit setting is KINDLESYNCER_OIDC_LEGACY_OWNER_SUBJECT, interpreted only under the configured verified issuer. To obtain a subject safely, an operator may deliberately enable OIDC with legacy state unassigned, log in to their own empty workspace, privately inspect their own /api/session identity and then stop the app and configure that exact subject. Verify the issuer, and never post the session response in chat. On restart an existing empty tenant can be promoted to the explicit owner; its former isolated files are preserved, not merged into legacy data. Assigning/removing/changing an existing owner or changing issuer/master key needs a separate migration decision; unsafe reassignment fails startup. Do not move, replace or re-encrypt the real vault speculatively.

New principals use private opaque user directories, separate observation databases and separate vault keys derived from the existing master key. Credentials from the legacy process environment must not be inherited by new users. Book mappings are managed per user, with existing syntax/count limits. Jobs reopen at startup and continue independently of browser logout. KINDLESYNCER_MAX_USERS defaults32 (1–128), and KINDLESYNCER_PROVIDER_PARALLELISM defaults4 (1–32). All registered runtimes are bounded; there is no user-deletion/migration API. New state lives under <configured_database>.users/<opaque-id>/ with separate observer.sqlite3, credentials and mappings.json; the private registry stores no raw subjects or IdP tokens.

## Acceptance before activation

Independent execution passed116 top-level tests+290 subtests, race/vet/module verification, static amd64+arm64 builds and UI handlers. Real Chromium used cross-site HTTPS localhost/127.0.0.1 fixtures: three signed A→B→A callbacks sent the Lax flow cookie, withheld the Strict app cookie, revoked the rotated session, kept mappings isolated and cleared state on logout. The OIDC candidate image built with actual Go1.27.4, remains scratch/static, and passed a network-none dummy legacy health smoke before deployment. It was then deployed with verified Authelia discovery/client configuration, OIDC metadata, correct issuer redirect, secure flow cookie, unauthenticated API rejection, private-only routing and restart persistence. Actual user login/MFA eligibility and explicit legacy-owner assignment remain separate. OIDC endpoint and redirect validation requires HTTPS; no insecure production test mode was added.

For continued acceptance, use a controlled mock IdP and synthetic users. Verify successful browser callback plus state/cookie/nonce/issuer/audience/azp/signature/expiry/replay failures; fresh sessions, CSRF/Origin/logout; two-user connections/mappings/DB/jobs isolation, copied-vault decryption refusal, restart persistence, bounds and explicit owner/non-owner behavior. No real Amazon/kosync calls or credentials are required. The live Authelia client is now configured, installed-version validated and reachable; user sign-in/MFA/token exchange remain human verification. Deployment did not sign in, create principals or assign old credentials.

## References

- https://www.authelia.com/configuration/identity-providers/openid-connect/clients/
- https://www.authelia.com/configuration/identity-providers/openid-connect/provider/
- https://www.authelia.com/integration/openid-connect/frequently-asked-questions/#how-do-i-generate-a-client-identifier-or-client-secret
- https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation
- https://github.com/coreos/go-oidc/tree/v3.16.0

Dependency baseline retains Go1.24 module compatibility: go-oidc/v3v3.16.0, x/oauth2v0.30.0, and go-jose/v4v4.1.9. Earlier josev4.1.4 is insufficient: later compatible fixes include JWK parsing GHSA-mgcc-cww5-fp2q (fixedv4.1.6), in addition to GHSA-78h2-9frx-2jm8 (fixedv4.1.4). Verify the resolved graph/build and reachable advisories during acceptance; compatible pins are not security guarantees. The module's minimum Go version does not imply that an unsupported Go1.24 toolchain should be used for production builds; use a currently supported patched compiler. CI now selects Go1.27.x and the Docker builder golang:1.27-alpine (official release evidence showed1.27.4 at the check). These minor selectors are mutable: refresh images/toolchains to receive patch fixes, and verify the actual build during acceptance.
