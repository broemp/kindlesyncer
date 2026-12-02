# How KindleSyncer reads progress — and what is not yet sync

This guide describes the Go implementation in this repository and separately labels public research and local experiments. Amazon's interfaces are private and may change. The target is eventual Kindle ↔ KOReader progress synchronization; **the current application does not implement that bridge**. All examples below are synthetic, use invented identifiers, and contain no real account data. Never copy a real token, cookie, callback URL, document identifier, title, raw provider response or identity into an issue.

## At a glance

| Layer | Current behavior | Evidence and limits |
| --- | --- | --- |
| App identity | Optional OIDC login and isolated per-user workspace | Live sign-in has been confirmed; app authentication is not Amazon or KOSync authentication. |
| Native device registration | Explicit Amazon sign-in and device registration; encrypted credentials | Registration is experimental and separately verified from reading. |
| Amazon document discovery | Explicit website PDOC first-batch read using temporary server-side cookies | A human confirmed catalog output. It is always potentially incomplete, even when empty. |
| Native PDOC progress | Explicit signed sidecar GET, no write | One 32-character PDOC read succeeded for one document at one time. This does not establish all-document, all-market, latest/furthest or write support. |
| Manual sync preview | Explicit, ephemeral native and KOSync reads for a user-supplied pair | Read-only preflight: pairing and native-to-KOReader mapping are unverified, so this preview cannot write. |
| Manual local-position write | Explicit two-step user-confirmed KOSync write | Uses an opaque user-provided local locator, not Kindle conversion; not automatically scheduled. |
| Existing observer | Polls explicit legacy Cloud Reader ↔ KOSync mappings and stores independent observations | It does not poll the native probe, convert positions, resolve conflicts or write progress. |
| Local KFX → EPUB research | Off-repository local-file mapping and actual KOReader-engine checks on a synthetic fixture | Not integrated into the product and not a contract for the cloud CDE location. |
| Automatic two-way sync | **Not implemented** | Same-edition identity, coordinate conversion, native SET and conflict/propagation semantics remain open. |

```text
Browser -- app session/CSRF --> KindleSyncer -- explicit registration --> Amazon
                                |            -- explicit catalog --> Amazon website
                                |            -- explicit native GET --> Amazon CDE
                                +-- legacy observer reads --> Cloud Reader + KOSync
                                               (independent observations, no bridge writes)
```

## Quick start and UI boundary

This revision's **Connections / Documents / Settings** interface may differ from an older running installation; verify its image/version. Sign in to the app first. In Connections, use the existing Amazon device connection or explicitly start registration, and separately save the existing KOSync server/account; saving KOSync does not test it. Use Test explicitly and treat only connected/verified feedback as success. In Documents, explicitly load the first batch, choose a supported document or enter its full ID, then separately click **Read native progress**. Selection only fills the input; it never reads. The manual native probe accepts exactly 10 or 32 ASCII letters/digits, preserving case. Unsupported IDs remain visible and disabled. A saved legacy mapping can supply a confirmed 10-character ID; an unsaved draft cannot.

Settings offers local connection removal and safe diagnostics. Opening diagnostics does not contact a provider. The local UI exposes no raw-capture/logging controls and no new Cloud Reader cookie-paste setup. Legacy Cloud Reader backend credentials and existing observer state remain supported; removing the old setup UI does **not** remove catalog's temporary website cookies. Local removal does not deregister the Amazon device remotely. Avoid unnecessary registration, retries, or sharing secrets.

## App identity, sessions, and storage

OIDC uses authorization code plus PKCE S256, state/browser binding and nonce; issuer, ID-token signature, audience and related claims are verified. The exact verified **issuer + subject**, not email, a proxy header, or a request-supplied tenant, selects the workspace. A browser session and the app's Origin/CSRF checks guard mutations. The app CSRF token is distinct from the Amazon website page's CSRF token below. App logout does not necessarily log out the identity provider. See [`internal/connect/oidc.go`](../internal/connect/oidc.go), [`docs/AUTHENTICATION.md`](AUTHENTICATION.md).

A tenant has its own Manager, encrypted vault, mappings, SQLite observations, background job and provider state. Jobs reopen on startup and are not tied to browser logout. The legacy owner remains unset: first login cannot claim old data; explicit verified-owner assignment is required. Native Amazon device credentials, website cookies and the KOSync account are separate from the app session.

The vault stores native registration, KOSync and optional legacy Cloud Reader credentials in an authenticated AES-GCM envelope, not plaintext. A separate 32-byte master key is required; OIDC tenant vault keys and opaque principal identifiers use domain-separated HMAC-SHA256 derivations. The envelope uses a random nonce and versioned associated data. Temporary website cookies and manual probe results are not saved to the vault or observer database. Separately authorized, default-off raw catalog diagnostics can capture secrets into a private temporary store; both debug settings and that store are absent in the deployed runtime. Expiry is not a forensic-erasure guarantee; see [operations](OPERATIONS.md#temporary-catalog-diagnostics). SQLite observations and mappings are nevertheless private reading data: encryption of the vault does not make the entire database secret-free. See [`internal/connect/vault.go`](../internal/connect/vault.go), [`internal/connect/tenant_storage.go`](../internal/connect/tenant_storage.go).

## API map: which action talks to whom?

| Action | Endpoint | Auth / persistence |
| --- | --- | --- |
| App login / session | OIDC authorization-code flow; `GET` / `DELETE /api/session` | App session only; per-tenant routing. Logout is local. |
| Register device | `POST /api/amazon/registration/start`, `POST /api/amazon/registration/complete`, `DELETE /api/amazon/registration` | Session + app CSRF/Origin. Completion saves encrypted native credentials; delete is local. |
| Load catalog | `POST /api/connections/registration/library` | Session + app CSRF/Origin; ephemeral cookies; no catalog persistence. |
| Read native progress | `POST /api/connections/registration/progress` | Session + app CSRF/Origin; explicit read; result not persisted. |
| Manual sync preview | `POST /api/sync/preview` | Session + app CSRF/Origin; explicit ephemeral pair; reads only, no mapping or observer state saved. |
| Connections / legacy observations | `/api/connections`, `/api/connections/kosync`, `/api/connections/kosync/test`, `/api/status`, `/api/books`, `/api/mappings` | Session and applicable mutation protections; connections use vault; mappings/observations use SQLite. |
| Amazon registration | Regional `/ap/signin`, `/ap/maplanding`, `/auth/register` | Browser sign-in followed by server-side code exchange. No password is collected by KindleSyncer. |
| Amazon catalog | `/ap/exchangetoken/cookies`, MYCD page and `/hz/mycd/digital-console/ajax` | Saved refresh token → isolated ephemeral website cookies. |
| Amazon native | `GET /FionaCDEServiceEngine/sidecar` | ADP token + RSA signature; read-only. |
| KOSync | `GET /users/auth`, `GET /syncs/progress/{document}`, `PUT /syncs/progress` | `x-auth-user` and `x-auth-key`; the PUT is a client primitive, **not called by the observer**. |

All app examples use an already authenticated browser session and its app CSRF/Origin protections. They are illustrative shapes, not commands with credentials.

## Native Amazon registration

In this revision's Connections screen, choose US or DE and explicitly consent to creating an Amazon account device. The client generates a random serial and PKCE verifier/challenge, then opens the regional HTTPS `/ap/signin` with an Audible iPhone-compatible profile and `device_auth_access` scope. Amazon handles sign-in and challenges. The human returns the final regional HTTPS `/ap/maplanding` address to the app; it must match the selected host, have no fragment/userinfo, and contain a single authorization code. Never share that address. The transaction is session-bound, time-limited and single-use; changing region invalidates the UI's pending state.

| Profile | Sign-in / landing host | Registration endpoint |
| --- | --- | --- |
| US | `www.amazon.com` | `https://api.amazon.com/auth/register` |
| DE | `www.amazon.de` | `https://api.amazon.de/auth/register` |

The server posts JSON to the selected registration endpoint. The actual request includes `registration_data` (device domain/profile, generated serial and device type), `auth_data` (client ID, authorization code, verifier, `SHA-256`, `DeviceLegacy`), `requested_extensions` (`device_info`, `customer_info`), and `requested_token_type` (`bearer`, `mac_dms`, `website_cookies`, `store_authentication_cookie`). A cookies object specifies the region's domain and an empty website-cookie list. The request uses `Content-Type: application/json`, a 15-second context and rejected redirects. The compatibility profile is derived from Audible iPhone community work, not a claim to be real Kindle hardware.

A successful response is read from `response.success.tokens.mac_dms` (`adp_token`, `device_private_key`) and optionally `response.success.tokens.bearer` (`access_token`, `refresh_token`). The app validates a complete RSA private key in supported PKCS#1 or PKCS#8 form, retains the generated serial and selected marketplace, and encrypts the credentials. ADP token + key sign the native read; the optional bearer refresh token enables website-cookie exchange. The serial identifies the registered device profile; the stored credential structure does not contain a separate directed ID, and this code does not establish a role for one. None of these establish a token lifetime, entitlement or remote revocation guarantee. Registration alone remains `registered_unverified`. See [`internal/registration/registration.go`](../internal/registration/registration.go), [`profiles.go`](../internal/registration/profiles.go), and [registration contract](NATIVE_REGISTRATION_CONTRACT.md).

## Website PDOC catalog: refresh token → cookies → page → list

A human explicitly selects **Load Amazon documents**. App request:

```http
POST /api/connections/registration/library
Content-Type: application/json
X-CSRF-Token: <app-session-csrf>

{}
```

This is not native registration and does not connect Cloud Reader. The backend snapshots the session's own saved native registration and uses the saved marketplace, never a browser-supplied host. If its optional refresh token is absent, a safe capability error is returned; do **not** re-register as an automatic remedy. Per-action website cookies remain in server memory and are not saved or sent to the browser.

1. `POST https://www.amazon.com/ap/exchangetoken/cookies` (US; DE uses `www.amazon.de`) with `application/x-www-form-urlencoded`: `app_name=Audible`, `app_version=4.60`, `source_token=<saved-refresh-token>`, `requested_token_type=auth_cookies`, `source_token_type=refresh_token`, `domain=.amazon.com` (or `.amazon.de`). The bounded JSON response must contain `response.tokens.cookies`, a domain-to-cookie-array structure with `Name` and `Value`. These placeholders denote secrets, not literal runnable values.
2. GET the regional website page paths, in order: `/hz/mycd/digital-console/contentlist/pdocsAll/dateDsc/`, `/hz/mycd/digital-console/contentlist/booksAll/dateDsc/`, then `/hz/mycd/myx`. Requests use scoped ephemeral cookies, HTML `Accept`, language, user-agent and reader referer. The **provider page CSRF token** is unrelated to app CSRF. The client parses bounded static classic inline scripts: a valid top-level `var csrfToken` takes precedence and is not overridden by a component token. When absent, supported unambiguous fallback forms, including literal object properties, can be accepted; conflicts and ambiguity fail closed. Goja's parser/AST is used without executing JavaScript and with source-map loading disabled. Candidate count/source and AST work/depth are bounded; preflight limits include 512 word runs, 1,024 punctuation characters and 128 opening delimiters.
3. `POST /hz/mycd/digital-console/ajax` with form fields `activity=GetContentOwnershipData`, URL-encoded `activityInput` JSON and the provider `csrfToken`. The request uses website cookies and form content type, JSON/text `Accept`, language, user-agent and referer. The logical JSON is:

```json
{"contentType":"KindlePDoc","contentCategoryReference":"pdocs","itemStatusList":["Active"],"showSharedContent":true,"fetchCriteria":{"sortOrder":"DESCENDING","sortIndex":"DATE","startIndex":0,"batchSize":1000,"totalContentCount":-1},"surfaceType":"LargeDesktop"}
```

A synthetic accepted provider shape is `{"success":true,"items":[{"asin":"AAAAAAAAAA","title":"Example"}]}`; the equivalent nested `GetContentOwnershipData.items` shape is also supported. Both arrays at once, missing/malformed items, unsafe or duplicate IDs and invalid recognized success flags are rejected, not silently turned into an empty library. The narrow exception accepts nested `success:false` **only** when root `success:true`, the exact nested wrapper has a nonempty validated item list, and no other rejection-like fields exist. That field veto applies specifically to this exception; unrelated error or status fields are not generally rejected outside it. Root false is not overridden. A recognized empty array means no items in this response, not an empty account; first-batch output is **always** `complete:false`, not a pagination or completeness claim.

The app response has `source: "amazon_website"`, `experimental: true`, `complete: false`, `books` containing only `asin`/`title`, and server UTC `observed_at`. It accepts up to 1,000 items. Redirects and challenges are rejected, not bypassed; exchange/catalog bodies are bounded to 4 MiB, each page to 2 MiB. The catalog operation has a 25-second context. Source: [`internal/nativekindle/library.go`](../internal/nativekindle/library.go), [`internal/connect/library.go`](../internal/connect/library.go), and [catalog guide](AMAZON_DOCUMENTS.md).

## Native PDOC progress read

Selecting a document only fills the field. The human separately initiates:

```http
POST /api/connections/registration/progress
Content-Type: application/json
X-CSRF-Token: <app-session-csrf>

{"asin":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
```

The synthetic ID above is 32 ASCII letters; 10-character ASCII alphanumeric IDs also pass the manual probe. Case and the entire value are preserved. Legacy observer mappings/configuration remain restricted to 10 characters; native support does not change mapping identity. Public [Flyleaf source](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleClient.swift#L360-L459) uses a catalog `asin` unchanged as its native PDOC key. One human 32-character read succeeded, but this is not a guarantee for other documents, accounts or marketplaces.

The server constructs a read-only request to the fixed endpoint:

```http
GET /FionaCDEServiceEngine/sidecar?type=PDOC&key=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA HTTP/1.1
Host: cde-ta-g7g.amazon.com
x-adp-token: <saved-adp-token>
x-adp-alg: SHA256withRSA:1.0
x-adp-signature: <base64-signature>:<date>
```

The RSA PKCS#1 v1.5 / SHA-256 signature covers UTF-8 bytes with exactly four LF separators and **no trailing LF**: `GET\n<path-with-query>\n<date>\n<body>\n<adp-token>`. The GET body is empty; date is UTC in `2006-01-02T15:04:05.000000+00:00Z` format. This is not the website refresh-token exchange. The fixed host is used by this implementation; region entitlement and other book types are not implied.

Synthetic provider response, followed by the app's sanitized result shape:

```json
{"payload":{"records":[{"type":"kindle.lpr","location":"12345","creationTime":"2026-01-01T00:00:00Z"}]}}
```

```json
{"experimental":true,"read_only":true,"content_type":"PDOC","record_type":"kindle.lpr","location":"12345","location_kind":"numeric_string","creation_time":"2026-01-01T00:00:00Z","observed_at":"2026-01-01T00:00:01Z"}
```

The parser selects exactly one `kindle.lpr` record; zero or multiple matches are distinct failures. A JSON integer or digit string is preserved exactly as a string (`integer` or `numeric_string`), including values too large for JavaScript numbers. Duplicate keys, invalid types, excessive nesting/counts and unsupported shapes fail closed. Provider creation time is optional original text, **not** a proven reading-event time; `observed_at` is the server's UTC observation. The manager gives this read a 10-second context; the client also bounds response to 1 MiB, rejects redirects and limits parsing. It makes no native write, retry, automatic poll or locator conversion. See [`internal/nativekindle/client.go`](../internal/nativekindle/client.go) and [`internal/connect/native.go`](../internal/connect/native.go).

## Manual local-position write

The Documents manual write is separate from the native/CDE preview. The user supplies the KOReader document identifier (1–256 ASCII letters, digits or underscores), a nonblank UTF-8 local locator (at most 16 KiB, no controls), and a finite fraction between 0 and 1. This opaque position is not validated against an EPUB, derived from Kindle cloud progress, or proof of book pairing. No new Kindle writes are performed. Automatic sync remains off.

Both POST endpoints require the browser session and normal CSRF/Origin protections. `POST /api/sync/manual/prepare` accepts exactly `{document, progress, percentage}` and performs one target GET, not a mutation. It returns a private `plan_token`, two-minute `expires_at`, `source_kind: USER_CONFIRMED_LOCAL_POSITION`, the supplied values, `target_state`, `before`, `requires_initialize`, and warnings. Review the matching book and local position; Grimmory may update book status, last-read/finished time, configured Hardcover and file progress. A missing target needs explicit initialization consent, but 404 does not prove a book exists: the matching book must already be imported.

Only after explicit confirmation, `POST /api/sync/manual/commit` accepts `{plan_token, allow_initialize}`. The session-bound token is single-use. The server re-reads and compares the target, then either returns `already_current` without a write or attempts at most one PUT and one readback GET. `verified` means the target GET observed the requested position, not that any device pulled or navigated there. Grimmory's status acknowledgement supplies no write time. Read-then-write is not atomic CAS: another client can race it. `outcome_unknown`, a network interruption, or an error with `write_attempted: true` may mean the write applied; review the target before another write and never retry blindly. A 400 or 409 requires correction or a new plan; 502 is a target-read failure, not app logout. Initialization and session/credential changes can invalidate plans. No automatic retry occurs.

## Manual sync preview

In Documents, choose or enter the native ID and explicitly enter the KOReader document identifier, then press **Preview sync**. Selection, status checks and credential saves do not initiate this preview. The strict JSON request contains only `native_document_id` (exactly 10 or 32 ASCII alphanumerics) and `kosync_document` (1–512 ASCII letters, digits or underscores). Neither ID is inferred from a title or saved as a mapping. Both provider credentials must be available before the first read. The preview shares existing native and KOSync rate/concurrency gates and discards results if the session or either credential generation changes.

A successful response has `mode: manual`, `direction: kindle_to_kosync`, `eligible: false`, `writes_enabled: false`, raw native `source`, observed KOSync `target` (possibly null), UTC server `observed_at`, and fixed blocked reasons `native_location_unmapped` and `pairing_unverified`. This is not a successful sync: a verified coordinate conversion and same-edition identity are still missing. No provider write or automatic scheduling is performed. Any future automatic sync must be separately opted in and follow an accepted manual write implementation.

## KOSync: explicit document progress, not a library

The client requires a valid HTTPS server and sends `Accept: application/vnd.koreader.v1+json` plus `x-auth-user` and `x-auth-key` for authenticated calls. A password is converted to the protocol's lowercase hexadecimal MD5 password key; a reusable key can instead be supplied unchanged. This is compatibility behavior, not a recommendation to reuse MD5 for new authentication designs.

The connection Test sends only `GET <base>/users/auth`. HTTP 200 must contain a JSON object in one of these forms:

- **Standard KOSync:** `{"authorized":"OK"}`. The existing standard contract permits additional fields. If `authorized` is present, it must be exactly the string `"OK"`; negative, empty, null or other malformed values never fall back to username matching.
- **Grimmory:** `{"username":"ExampleReader"}`, with `authorized` absent and **no other fields**. The nonempty string must exactly match the requested username, including case and whitespace. Unknown fields (including error/status fields) and duplicate username members—even matching values or escaped spellings of the same key—are rejected for this form. Original JSON members are checked before duplicates can be lost to map decoding; arbitrary HTTP 200, HTML, empty objects and wrong identities are not successes. The shared map decoder and response bounds remain unchanged.

For Grimmory, the documented base is, for example, `https://library.example.com/api/koreader`. A trailing slash on the base is trimmed before `/users/auth` is appended; path prefixes are preserved. Configure the separate KOReader credentials under **Settings → Devices**, not an assumed main-login/SSO password. Choose **Password** for that password, or **Reusable key** only for its already-computed MD5 digest. The username response is documented in pinned [`KoreaderService.authorizeUser`](https://github.com/grimmory-tools/grimmory/blob/d3aa2af5ac030de754d8f360162e589478c614a3/backend/src/main/java/org/booklore/service/koreader/KoreaderService.java); see the [official setup guide](https://grimmory.org/docs/integration/koreader/) and [protocol research](research/kosync.md#grimmory-authentication-compatibility).

This supports **authentication only**, not a claim of end-to-end Grimmory progress compatibility. Grimmory progress requires KOReader Sync enabled and matching library book hashes/files; missing books or progress can return 404 rather than standard KOSync's empty object. The preview reports that response as unavailable; it does not distinguish the cases or imply it is safe to create progress. The separate manual write uses user-provided local positions, not conversion. Native CDE coordinate conversion and native writes remain unestablished.

```http
GET /users/auth
GET /syncs/progress/AAAAAAAAAA
PUT /syncs/progress
Content-Type: application/json

{"document":"AAAAAAAAAA","progress":"/body/DocFragment[1]/body/p[1].0","percentage":0.25,"device":"Example","device_id":"ExampleDevice"}
```

These are **three separate illustrative requests**, not a sequence automatically sent by the observer. GET returns an empty object for no progress, or matching `document`, nonempty string `progress`, finite `percentage` in `[0,1]`, and optional `device`, `device_id`, numeric `timestamp`. PUT expects a matching document and numeric timestamp in its response. The repository has an explicit `WriteProgress` client method, but the observer and manual preview never invoke it. Its local acknowledgement parser accepts the standard matching document and timestamp, or the strict Grimmory status-only response; the latter has an unknown timestamp. A write error may follow an applied mutation, so do not blindly retry. This does not establish installed-provider compatibility or device navigation. `GET /healthcheck` is unauthenticated. The client uses 10-second timeouts, rejects redirects and bounds JSON responses; 401/403 are authentication failures, 429/5xx transient, and other invalid responses protocol failures. See [`internal/kosync/kosync.go`](../internal/kosync/kosync.go) and [KOSync research](research/kosync.md).

Standard KOSync looks up an already-known document identifier; it does not enumerate titles or derive an Amazon ID. KOReader v2026.07.1's default `getDocumentDigest()` binary route uses `util.partialMD5`, not full-file MD5. In one synthetic 5,622-byte fixture the installed routine sampled 1,024 bytes each at offsets 0, 1024 and 4096; those fixture offsets are **not** a universal formula. KOReader has alternative filename/metadata matching choices; no particular account/plugin configuration is assumed here. Verify the digest against the exact EPUB and configured mode. An XPointer/page and a Kindle decimal are different coordinates; percentage alone is not a generic navigation target. See the pinned [KOReader KOSync API](https://github.com/koreader/koreader/blob/f748eaa9694297025e3968174bb4484d7d62a860/plugins/kosync.koplugin/api.json), [KOReader utility source](https://github.com/koreader/koreader/blob/f748eaa9694297025e3968174bb4484d7d62a860/frontend/util.lua) and [server progress handler](https://github.com/koreader/koreader-sync-server/blob/46ef6b84a3930b3f0265efac74899f2256c158f1/app/controllers/1/syncs_controller.lua#L195-L241).

## Existing observer and failure boundaries

The Go background observer polls configured exact-10-character ASIN ↔ KOSync document mappings: legacy Cloud Reader and KOSync are read independently. The older Python prototype is historical, not the active path. Its legacy Amazon read uses `GET https://read.amazon.com/service/mobile/reader/startReading?asin=AAAAAAAAAA&clientVersion=20000100` with `Accept: application/json`, a saved `Cookie` and `x-adp-session-token`; these are Cloud Reader credentials, not the native ADP token/key. A synthetic accepted response is `{"lastPageReadData":{"position":"12345","syncTime":"2026-01-01T00:00:00Z","deviceName":"Example"}}`: position is required; sync time and device name are optional. The client bounds responses to 1 MiB, rejects redirects and treats authentication or HTML challenge failures distinctly. It does not derive a KOReader locator from this position. See [`internal/amazon/amazon.go`](../internal/amazon/amazon.go). Each latest value and observation time are stored separately in SQLite; failure marks a source stale and retains its previous value/time only while the mapping remains unchanged. Mapping replacement prunes obsolete observations and is serialized with polling. Authentication/challenge can pause one source; transient/rate failures back off from one minute up to one hour while the other source remains independent. There is no native background polling or conflict resolution/write. See [`internal/app/app.go`](../internal/app/app.go), [`internal/observer/observer.go`](../internal/observer/observer.go), [`internal/observer/mappings.go`](../internal/observer/mappings.go).

Catalog and native progress have separate 60-second attempt buckets but share a per-manager native in-flight slot and an aggregate provider gate. Session and native-credential generation are checked before publishing, and UI generation guards discard stale responses. App `401` denotes a missing/ended app session; provider 401/403 are sanitized domain **502**, not SSO logout. Local origin/CSRF failures are 403; missing registration/refresh capability or credential changes can be 409; limits are 429. Catalog failure is not an empty batch. Fixed safe `native_library_` codes can include allowlisted `diagnostic_stage` and, for catalog schema, a fixed reason; see [catalog API errors](AMAZON_DOCUMENTS.md#api-contract). Never infer expiry, entitlement or a cause from a generic error. Diagnostics may report only safe state/status/code/stage/reason/time; do not include raw bodies, cookies, tokens, identifiers, titles, identities or keys.

## Local-file research is not cloud sync

A separate, off-repository experiment investigated local KFX and structured sidecar positions. Local LPR and FPR are distinct concepts, even if a particular sample resolves them to the same point. An EID, offset and PID require actual map-run validation; a structural node or image can consume a position without being text. Do not select the nearest paragraph and call it exact. A chapter-start fallback is **inexact**, not an exact position.

The pinned [NickelInkSync KFX parser](https://github.com/dkuester/NickelInkSync/blob/4051ea1011d16d2d883e5903b1f66cd8459f22eb/src/kfx.rs) handles sectioned `$265` + `$609` maps; the public [KFX Input position walker](https://github.com/frutadoconde/KFX-Input/blob/57fd6cb3fb4e75bf7bfe791855a00c5be0b484d0/kfxlib/yj_position_location.py) also describes flat `$265` absolute-PID maps and non-text positions. A local adapter resolved the observed flat layout while retaining PID/run/offset guards. KFX Input is GPL-licensed research, not code copied into this product; Nickel's MIT-licensed work was preserved off-repository. Neither became a product dependency. Goja's parse-only catalog parser, by contrast, **is** a product dependency.

For a synthetic three-chapter case, declared reading order and `$169`/`$170` were authoritative. Complete unique ordered text-block sequences and headings were checked across all chapters before matching ambiguous repeated paragraphs within a proven chapter. Actual KOReader engine validation checked `isXPointerInDocument()` before `getPageFromXPointer()`: the binding can return page 1 for an invalid pointer. Correct chapter bounds are essential when text repeats. This establishes scoped **local-file** candidates, not an equivalence with a live GUI position or Amazon's cloud integer.

The current CDE location's unit and radix are not publicly established. Preserve its digit representation; do not assume PID, hexadecimal, displayed location, percentage, or a fixed ratio. A historical MOBI-specific displayed-location divisor is not a modern CDE contract. One empirical fit is not a conversion rule. Provider `creation_time` is not proven to be a local reading event.

## What must be solved before actual sync

1. Establish same-book, same-edition identity, including the actual KOSync digest and source EPUB. A title, inferred hash, or percentage is not sufficient.
2. Prove a document-specific mapping from the native CDE value to an actual KOReader page/XPointer and back. Local KFX positions alone do not prove the cloud unit.
3. Independently establish the Amazon native SET endpoint, method, payload, authorization, conflicts, persistence and device propagation. A GET is not evidence that a SET exists or works.
4. Define conflict policy, clock semantics, offline handling and loop prevention; KOSync is last-write-wins without atomic compare-and-swap.
5. Separately validate synthetic parsers, production build/runtime, actual authorized GET, local reader-engine resolution, and eventually explicitly authorized real-account write/read-back and cross-device propagation. Passing one layer is not passing the others.

See [native protocol research](research/native-progress-sync-contract.md), [Amazon discovery research](research/amazon-library-discovery.md), [probe guide](NATIVE_PROGRESS_PROBE.md), [operations](OPERATIONS.md), and [architecture](ARCHITECTURE.md).
