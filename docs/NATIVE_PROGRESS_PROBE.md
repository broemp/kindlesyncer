# Manual native Kindle progress probe

## Purpose and current status

The manual probe checks whether a user's saved experimental device credentials can read a personal-document progress record. It is **not sync**, a locator converter, a purchased-book compatibility claim or a native write implementation. Independent execution passed127 top-level+321 subtests/race/vet/static builds/Node and integrated TLS/mock-OIDC Chromium tests; focused source review closed. Deployed commit `248d2b4…` includes the catalog correction; the 32-character manual progress candidate is not yet deployed; see [deployment](DEPLOYMENT.md) for the full image/manifest and preservation record. Real saved-credential authorization remains a human probe, not an automated-test claim.

No local setup, credential export or second registration is needed. The deployed app's verified session selects the user and their encrypted vault. An operator must not select another tenant by guessed identity or extract a user's credentials to make the request.

## Use

1. Open https://kindlesyncer.broe.me/ locally and sign in with SSO if needed.
2. Keep the existing saved device registration. Open its native-registration section.
3. Enter the Amazon document ASIN for a **Send to Kindle / PDOC** document. The deployed probe accepts exactly 10 ASCII letters/digits. A candidate, pending review and deployment, also accepts exactly 32 ASCII letters/digits and preserves the entire value and case in the signed request; its 32-character native progress compatibility is unverified. The [document chooser](AMAZON_DOCUMENTS.md) fills this field without reading progress; the candidate enables supported 32-character choices. Unsupported formats remain visible and disabled. Mapping/config validation remains 10 characters.
4. Explicitly select **Read native progress (experimental)**.
5. Read the result in that session. No reading position is written anywhere. Do not re-register automatically after a failure.

The completed controlled catalog test does not authorize further provider or credential calls. Only this explicit action initiates a native progress request. Startup, login, registration, status refresh, observer polling and rendering do not probe. The separate explicit document load initiates a catalog request, not a progress read. [Temporary catalog-only diagnostics](OPERATIONS.md#temporary-catalog-diagnostics), including consent-gated raw capture, do not trace progress. The two actions share one native in-flight slot and the aggregate provider gate, but have separate 60-second attempt buckets. No automatic retry, refresh, alternate profile, EBOK fallback or new device registration is performed.

A successful result preserves the exact location as a decimal **string**, including integers larger than JavaScript's safe-number range. Record/content type, original representation, optional provider creation time and server observation time are shown separately. Do not interpret the raw location as percentage, displayed Kindle location, a latest-versus-furthest guarantee, EPUB CFI, KOReader XPointer or page. A successful read does not establish write entitlement or other books/markets.

## Authenticated API

```text
POST /api/connections/registration/progress
Content-Type: application/json
<existing session and CSRF protection>

{"asin":"B012345678"}
```

The ASIN above is synthetic. The API field remains `asin`; the candidate's 32-character support does not change the raw integer progress result. Body parsing is strict and bounded; no client-selected tenant or provider URL is accepted. A browser session and the existing Origin/CSRF checks are required; a global admin token is not an OIDC bypass.

Success includes:

```json
{
  "experimental": true,
  "read_only": true,
  "content_type": "PDOC",
  "record_type": "kindle.lpr",
  "location": "190065",
  "location_kind": "integer",
  "observed_at": "2026-01-01T00:00:00Z"
}
```

Values are synthetic. `location_kind` may be `numeric_string`; `creation_time` is optional original provider text, not an asserted ordering clock. No raw response or arbitrary provider fields are exposed. Probe results are not written to the observer database or vault. Credential replacement/deletion and session revocation invalidate pending results; the UI additionally guards account/credential generations and clears inputs/results/errors on boundaries.

Errors contain fixed safe `error` text and a closed `code`:

| HTTP | Meaning / codes |
| --- | --- |
| 400 | `native_invalid_request`, `native_invalid_asin` |
| 401 | App session required/ended; not upstream credential failure |
| 403 | Local Origin/CSRF rejection |
| 409 | `native_not_registered`, `native_credentials_changed` |
| 429 | Local rate/concurrency limit or bounded rate handling |
| 502 | Native authorization/forbidden/redirect/unavailable/unsupported/no-progress/ambiguous-response domain failure |
| 503 | Other local unavailable failure |

Upstream401/403 become502 with `native_unauthorized`/`native_forbidden`; they do not log the user out of SSO or establish token expiry. Forbidden/no-progress/schema failures can reflect unsupported credentials, book type, routing, entitlement or private API changes. Do not diagnose their cause from the generic category alone. Never paste cookies, tokens, private keys, callback URLs, session objects or raw provider responses in chat/logs.

## Protocol and limits

The source-derived candidate is the fixed HTTPS PDOC sidecar GET at cde-ta-g7g.amazon.com, signed with the matching saved ADP token/device RSA key. Normal TLS verification, rejected redirects, bounded timeout/body/JSON nesting/record count, decoded duplicate-key rejection and unambiguous exact-record selection are required. There are no writes, guessed native SETs or automatic annotations fallback.

The endpoint and signature come from a pinned community implementation; this is not an official Amazon API. DE routing/entitlement and purchased-book behavior have not been established by that source. See research/native-progress-sync-contract.md for signing details, provenance and limitations.

## From a read to actual sync

A native read only proves this request worked for that document at that time. Standard KOSync navigates via a real document-specific page or XPointer, not percentage alone. Actual sync still requires a validated same-edition conversion and, for KOReader-to-Kindle, an evidenced native write contract with persistent read-back and device propagation. No such capability is implied or enabled by this probe.
