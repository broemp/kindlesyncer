# Experimental Amazon document chooser

**Status:** deployed commit `1bb8b0c…` serves a catalog confirmed by the human in the UI and supports 10- or 32-character manual progress IDs. A controlled catalog read returned a nonempty, experimental, incomplete batch. One human 32-character PDOC progress read succeeded; neither result establishes a complete library, purchased-book support or progress availability for every item. The completed test does not authorize further provider or credential calls. See [status](STATUS.md) and [research](research/amazon-library-discovery.md).

The catalog client parses bounded static classic inline scripts: a valid top-level `var csrfToken` takes precedence over component tokens; when absent, supported unambiguous fallback forms including literal object properties can be accepted. Conflicts and ambiguity fail closed. Pinned Goja is used for parsing only, with source-map loading disabled: no JavaScript engine or evaluation runs. Catalog parsing accepts root explicit true with the exact wrapper and nonempty valid items despite nested false; this overrides only that nested flag and requires no additional rejection-like fields. That field veto is specific to this exception; root false, item validity and empty-result guards remain enforced. Results remain experimental and always incomplete.

## Use

1. Sign in and open your existing native registration. The chooser can also offer server-confirmed saved mappings; unsaved dirty drafts are not choices.
2. Optionally select **Load Amazon documents**. Only this explicit action uses your own saved native registration's optional refresh token to obtain temporary, server-only, unsaved website cookies and request the first batch of Amazon personal documents (PDOC). If refresh capability is missing, the safe error means this action is unavailable; it is not an instruction to re-register.
3. Choose a supported document or saved mapping to fill the ASIN field. Selection does not read progress. Unsupported identifiers are displayed intact but disabled, not truncated or guessed. The deployed probe accepts exactly 10 or 32 ASCII alphanumeric characters, preserving the whole identifier and its case. The chooser enables supported 32-character values; progress remains experimental and document-specific. Mapping/config validation remains 10 characters.
4. Separately click **Read native progress (experimental)** to attempt a read; see the [probe guide](NATIVE_PROGRESS_PROBE.md).

Raw capture is default off and includes secrets; it requires explicit bounded operator enablement and one-attempt human consent. The historical window expired and will not automatically renew. The planned rollout leaves the raw environment and mount off. Further provider or credential tests require separate authorization. See [operations](OPERATIONS.md#temporary-catalog-diagnostics).

Every catalog result is potentially incomplete, even a recognized empty batch: it does not prove the account has no documents. Failure is distinct from an empty result. The action does not automatically request progress, re-register, connect Cloud Reader, download content, write progress, convert positions or sync. No request is made automatically on startup, login or rendering.

Standard KOSync has no title/document listing API, and its document hashes cannot yield Amazon ASINs. Saved mappings can supply explicitly paired ASINs; discovery does not establish same-edition pairing or locator conversion.

## API contract

`POST /api/connections/registration/library` requires a browser session and existing Origin/CSRF checks. Ordinary requests use `{}`; explicit one-attempt raw consent uses `{"debug_raw":true}`. Parsing is strict: unknown or duplicate fields, null and non-Boolean values are rejected. Disabled or expired capture returns 409 `native_library_raw_capture_unavailable`. Consent resets after use and authentication or native-credential generation boundaries. No tenant or provider selection is accepted. A successful response has `source: "amazon_website"`, `experimental: true`, `complete: false`, `books` (an array of objects with `asin` and `title`) and `observed_at` (server observation time). A recognized empty array is success with the limited meaning above, not a failure or completeness claim.

Errors have fixed safe text and a `native_library_` code. A known provider-stage error may also include `diagnostic_stage`, limited to `cookie_exchange`, `cookie_schema`, `csrf_page`, `catalog_request` or `catalog_schema`. Unknown stages and local, factory, stale, session and credential errors omit it. Optional `diagnostic_reason` is emitted only for `unsupported_response` at `catalog_schema`, with one of these 12 fixed values: `invalid_json_object`, `invalid_success`, `success_false`, `missing_items`, `ambiguous_items`, `invalid_wrapper`, `invalid_items`, `items_limit`, `invalid_item`, `invalid_asin`, `duplicate_asin`, `invalid_title`. Explicit `success: false` normally yields `success_false`, distinct from a non-Boolean `invalid_success`; the narrowly scoped nested-false exception described above applies in the catalog client. Absent success flags remain accepted. Unknown reasons and local, factory, stale, session and credential errors omit the reason. The UI displays only guarded, allowlisted values as text. Error codes, text and HTTP statuses are unchanged; successful responses retain the five fields above.

| HTTP | Code suffixes |
| --- | --- |
| 400 | `invalid_request` |
| 401 | `session_required`, `session_ended` |
| 403 | `forbidden` (local Origin/CSRF rejection) |
| 409 | `not_registered`, `missing_refresh_token`, `credentials_changed` |
| 429 | `rate_limited` |
| 502 | `invalid_credentials`, `unauthorized`, `forbidden`, `redirect_rejected`, `challenge`, `unsupported_response`, `unavailable` |

Provider 401/403 responses map to 502 domain failures, not an application-session logout or a diagnosis of why Amazon rejected the request. Unsupported methods and malformed paths retain the router's existing behavior. Do not share secrets, cookies, raw provider responses or private document data when reporting a failure.

The session selects the tenant and its saved native credentials; session and native credential generation are rechecked before publishing results. Catalog and progress have separate 60-second rate buckets but share a native in-flight slot and provider gate. Website cookies are isolated per action and not persisted. No live compatibility or completeness follows from these protections.
