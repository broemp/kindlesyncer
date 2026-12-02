# Native Kindle ↔ KOReader sync: implementation boundary

For current implementation, messages and evidence, see the [sync protocol guide](../SYNC_PROTOCOL.md). The investigation below is historical; a later human manual read succeeded for one 32-character PDOC, without establishing conversion or writes.

## Current outcome

The user confirmed successful live OIDC login and device registration. Neither establishes native progress access or conversion. Source research supports an **experimental PDOC read candidate**, not a complete bidirectional remote sync implementation. No provider calls, credential reads, registration retries or progress writes were performed for this investigation. No sync implementation is claimed here.

Material unanswered questions: purchased Kindle books versus Send to Kindle documents; original EPUB availability; an exact relationship between remote CDE position and a book-specific position map; and a native progress SET contract.

## Native read candidate

Pinned [Flyleaf KindleClient.swift](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleClient.swift#L414-L459) constructs:

```text
GET https://cde-ta-g7g.amazon.com/FionaCDEServiceEngine/sidecar?type=PDOC&key=<document-ASIN>
x-adp-token: <saved ADP token>
x-adp-alg: SHA256withRSA:1.0
x-adp-signature: <standard-base64 RSA signature>:<date>
```

This uses the corresponding device RSA private key, not the Cloud Reader session token. The empty-body GET signs the exact method and serialized path including query; preserve the cited query order. The private key never goes into a request.

[ADPSigner.swift](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/ADPSigner.swift#L20-L59) signs the UTF-8 bytes of these five fields, separated by LF with no final LF, using RSA PKCS#1 v1.5/SHA-256:

```text
METHOD\npath-including-query\ndate\nbody\nadp_token
```

Its date format is `yyyy-MM-dd'T'HH:mm:ss.SSSSSS'+00:00Z'`. The unusual literal suffix is source behavior, not a general Amazon signing specification. Any implementation should preserve it in compatibility tests and use the same bytes for signing and transmission. Reuse the bridge's strict bounded PKCS#1/PKCS#8 PEM/standard-base64-DER parser contract rather than a permissive upstream importer.

[Endpoint notes](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/docs/kindle-endpoints.md) report a real PDOC read using the Audible-derived profile. This is an upstream community report, not independent verification for this user's credentials or marketplace. The reported response has `payload.records[]` with exact record type `kindle.lpr`, an integer/numeric-string `location`, and `creationTime`. Preserve locator and timestamp provenance. Do not assume first-record precedence, equate latest with furthest, accept ambiguous multiple matching records, or turn a raw location into a percentage without a proven denominator.

The same source constructs a separate signed `getAnnotations?filter=last_read&type=...&key=...&guid=...` read. That is not an evidenced native write or a sufficiently specified automatic fallback. The PDOC result does not prove EBOK entitlement, DE routing, arbitrary sideloaded-file identity, token refresh behavior or another device's propagation.

## Native write remains unestablished

No inspected source establishes a current remote native SET method, endpoint, body, conflict semantics, idempotency or official-device propagation. Do not guess a POST/PUT sidecar operation from the GET.

A distinct [Cloud Reader candidate](https://github.com/ryanbbrown/kindle-api/blob/daa8289692ebc6ce550b0691df3d29c6164574b4/src/api/still-reading.ts#L20-L55) constructs `GET https://read.amazon.com/service/mobile/reader/stillReading` with ASIN, GUID, Kindle session, lastPageRead, `positionType=YJBinary`, time offset and client version. Its function name does not establish POST. It needs a web-reader session token/cookies, not the saved native ADP token/key. A 2xx response is not proof of persistent position change or propagation. This is not a substitute for the missing native write contract.

## KOSync requires a usable locator

Pinned [KOReader consumer](https://github.com/koreader/koreader/blob/f748eaa9694297025e3968174bb4484d7d62a860/plugins/kosync.koplugin/main.lua#L706-L713) navigates using `progress`:

- Paged documents: `tonumber(progress)` → `GotoPage`.
- Rolling documents such as EPUB: `progress` → `GotoXPointer`.

Its [pull logic](https://github.com/koreader/koreader/blob/f748eaa9694297025e3968174bb4484d7d62a860/plugins/kosync.koplugin/main.lua#L810-L930) uses percentage for ordering/comparison/prompts, not as a replacement locator. It may skip navigation when rounded percentages match. Publishing a percentage as an XPointer or page is therefore not working sync; a valid document-specific locator and consistent percentage are required.

An ASIN is not a KOSync document checksum. Same-original-EPUB confirmation helps edition pairing but does not prove that a CDE integer is a KFX position, CFI, XPointer or page.

## Evidence-backed local-file alternative

[NickelInkSync](https://github.com/dkuester/NickelInkSync/blob/4051ea1011d16d2d883e5903b1f66cd8459f22eb/README.md#L193-L209) documents experimental **one-way** Send-to-Kindle support using an actual Kindle's `.sdr` progress and `.kfx`, plus the original EPUB. It refuses Kindle pull and skips encrypted purchased books.

Its [converter](https://github.com/dkuester/NickelInkSync/blob/4051ea1011d16d2d883e5903b1f66cd8459f22eb/src/kindle.rs#L3-L23) maps KFX block `eid` and code-point offset through a book-specific map. It requires [position-map matching](https://github.com/dkuester/NickelInkSync/blob/4051ea1011d16d2d883e5903b1f66cd8459f22eb/src/kindle.rs#L68-L83), handles whitespace/inline-element/conversion differences and can mark chapter-start fallback inexact. This does not establish that remote CDE `location` supplies those fields.

The on-device [kindle-sync.koplugin position map](https://github.com/cisidro93/kindle-sync.koplugin/blob/8dfe705e839f37d82756ea3b633e67d71890334a/lua/lib/position_map.lua#L130-L239) is additional book-specific conversion prior art, not a remote Amazon SET API. No DRM or authentication circumvention is proposed.

## Repository integration and acceptance

Current code has a separate Cloud Reader reader, native credentials in each encrypted tenant vault, an observer storing independent source values, explicit ASIN/KOSync-document mappings, and a KOSync write primitive. It has no native signer/reader/writer or locator converter. Tenant isolation and the aggregate provider gate already exist.

Once the book/source requirements are resolved, the smallest source-backed increment is an explicitly opted-in experimental PDOC observer:

1. Exact cited GET/signature fixtures with synthetic keys; fixed HTTPS destination and no credential-bearing redirects.
2. Bounded strict response parsing; exact positions, record type and timestamp provenance; reject ambiguous records.
3. Distinct native source/status, independent of Cloud Reader, preserving tenant boundaries and provider limits.
4. No implicit polling solely from registration; no progress writes or claims of end-to-end sync.
5. Separately authorized live read and format-specific mapping validation before choosing a write path.

For actual sync, establish the target locator and native SET contracts first. Reading-event time, provider record time and KOSync receipt time are different. Newest-time and furthest-only policies both need explicit conflict/backward-movement handling. KOSync has no established CAS, and timeouts may follow a committed write: snapshot, reconcile and never blindly retry. Verify persistent read-back and physical-reader application before claiming working sync.

Research evidence: `result:native-sync-protocol#2`; repository reconnaissance: `result:sync-code-map#1`. This is an implementation-boundary report, not a completed sync feature.
