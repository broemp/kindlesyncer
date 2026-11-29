# Authentication lifetime and web-UI feasibility

## Evidence limits

Follow-up public-source research; no Amazon credentials, registration or live endpoint tests were used. The Cloud Reader adapter accepts an existing Cookie header and deviceSessionToken; it neither acquires nor refreshes them. Web UI connection management and optional native registration are implemented and deployed, with offline/browser validation. This is not live Amazon compatibility evidence.

## Lifetime

No fixed lifetime for the Cloud Reader cookie set or deviceSessionToken was established. Cookies have individual expiry/session rules and can be invalidated server-side. Community Cloud Reader notes describe token acquisition but not a reliable expiry/renewal contract. Actual longevity must be measured with an authorized account and specified marketplace; no universal TTL should be promised.

Amazon's public Login with Amazon documentation includes an access-token response example with `expires_in: 3600`. This is not evidence of the lifespan of Cloud Reader cookies, deviceSessionToken, native Kindle ADP credentials or refresh tokens. Public Login with Amazon scopes do not establish authorization to private Kindle progress endpoints.

The unofficial Audible client describes refreshing access tokens and registration credentials lasting until deregistration. That is Audible prior art, not a verified Kindle guarantee.

## Web UI

A guided setup/status/disconnect UI is feasible. A normal self-hosted web page cannot read Amazon-domain cookies or inspect the Amazon login page, due to browser origin and cookie protections. Do not collect Amazon passwords, intercept an iframe, or bypass MFA/challenges. Opening an Amazon login page alone does not return usable Kindle credentials to our server.

A different native-device route has community prior art: browser-based PKCE sign-in, registration exchange, ADP token and device private key, then signed native requests. This requires a separate adapter and live protocol validation, not merely replacing the Cloud Reader constructor arguments. Callback delivery to the intended client remains unproven; do not assume an arbitrary self-hosted redirect is accepted.

The experimental flow uses a session-bound, single-use, expiring local transaction and PKCE verifier, with the user pasting the final Amazon URL rather than assuming an arbitrary callback. It requires explicit consent to create an account device, authenticated CSRF-protected mutations, strict URL validation and encrypted credentials under a separately protected key. The compatibility profile derives from Audible iPhone prior art, not a verified Kindle hardware identity. Registration is `registered_unverified`: no signed native progress reader exists, and native credentials are not known to work on Cloud Reader. Local deletion is not remote revocation; use Amazon device management. Do not log the pasted URL or secrets.

## Current direction and remaining checks

1. UI connection states distinguish configuration from a successful test; do not show a guessed expiry countdown. Dynamic connect, test and disconnect are designed to avoid restart, while manual environment provisioning remains supported.
2. With authorization and a test account, measure cookie metadata, device-token longevity and logout/revocation behavior. Record sanitized, dated fixtures.
3. Validate the experimental registration transaction separately from any future signed read. Marketplace coverage, native token lifetime, renewal and remote deregistration remain unknown; no automatic refresh is promised.

These steps do not resolve cross-reader position conversion or authorize automatic progress writes.

## Sources

- [Amazon authorization-code grant](https://developer.amazon.com/docs/login-with-amazon/authorization-code-grant.html)
- [MDN cookie behavior](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/Cookies)
- [Flyleaf community Kindle endpoint notes](https://github.com/tldev/flyleaf/blob/main/docs/kindle-endpoints.md)
- [Flyleaf native registration code](https://github.com/tldev/flyleaf/blob/main/Sources/Flyleaf/Kindle/KindleDeviceAuth.swift) and [Audible login code](https://github.com/mkb79/Audible/blob/master/src/audible/login.py): community PKCE and Audible iPhone profile prior art, not verified Kindle identity.
- [Audible registration code](https://github.com/mkb79/Audible/blob/master/src/audible/register.py) and [token refresh code](https://github.com/mkb79/Audible/blob/master/src/audible/auth.py): Audible behavior, not a Cloud Reader or Kindle TTL guarantee.
- [Audible external-browser authorization](https://audible.readthedocs.io/en/stable/auth/authorization.html): manually copying the final URL. Links track moving branches or documentation; pin revisions before relying on them.
