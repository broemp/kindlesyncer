# Native Kindle Android/iOS protocol emulation: feasibility

## Conclusion

Native Kindle-app emulation is **not established as a working bidirectional sync route** by the inspected public evidence. Community implementations demonstrate private signed request construction and report a personal-document progress read. They do not establish a complete current Kindle Android/iOS registration profile, native progress-write contract, or propagation to official Kindle devices. There is insufficient evidence to prefer Android over iOS.

The current bridge uses an **Audible iPhone-derived experimental profile**, not a genuine Kindle Android/iOS identity. Changing the user-agent, app name or device name alone does not implement authorization, key exchange, signatures, endpoints or progress semantics. The latest observed Amazon HTTP400 remains unexplained; it is not evidence that app emulation is required or sufficient.

This report incorporates the separate read-only research assignment `result:native-kindle-sync-research#1`. The Lead wrote this artifact from that completed handoff; no app implementation, binary analysis, credentials or live account requests were used in the research.

## Evidence and confidence

### Registration and authorization

[Pinned Flyleaf authentication](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleDeviceAuth.swift) uses device type `A2CZJZGLK2JJVM`, an Audible iPhone profile, browser PKCE authorization and POST `/auth/register`. It requests bearer/mac_dms/cookie tokens and parses an ADP token plus device private key. This is source evidence of request construction, not proof of current server acceptance or a genuine Kindle-app profile. Its request has no app secret, but that does not establish that a newly emulated Kindle Android/iOS client can authorize similarly.

[Official Login with Amazon authorization-code documentation](https://developer.amazon.com/docs/login-with-amazon/authorization-code-grant.html) describes its own supported authorization flow. It does not grant private Kindle scopes or establish this registration endpoint's contract. Current native-app attestation, customer/device-key binding and 2FA requirements remain unknown; any account challenge must be completed by the user, never bypassed.

### Read and signing

[Pinned Flyleaf endpoint notes](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/docs/kindle-endpoints.md) report an end-to-end personal-document read:

```text
GET /FionaCDEServiceEngine/sidecar?type=PDOC&key=<asin>
```

They describe `payload.records[]` entries with `type=kindle.lpr`, `location` and `creationTime`. This is a **community-reported result**, not an independently validated current read. PDOC evidence must not be generalized to purchased books, other record types or native writes; the notes' asserted verification date is not independent verification.

[Flyleaf's signer](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/ADPSigner.swift) constructs RSA-SHA256 signatures over:

```text
METHOD\npath\ndate\nbody\nadp_token
```

It uses `x-adp-token`, `x-adp-alg` and `x-adp-signature`. This proves source behavior, not a current server contract. Historical [whispersync-lib request code](https://github.com/ptbrowne/whispersync-lib/blob/master/whispersync-client/src/request.js) has different headers and a fixed timestamp; do not combine those as one verified protocol. That link is a moving branch, not pinned evidence.

### Writes and actual sync

No adequately evidenced current native progress-write payload, conflict contract or official-device propagation result was established. `last_read`, `kindle.lpr`, latest location and furthest location must not be assumed equivalent.

The community [kindle-api still-reading implementation](https://github.com/ryanbbrown/kindle-api/blob/main/src/api/still-reading.ts) provides a **Cloud Reader write candidate**, using ASIN/GUID/session, lastPageRead, YJBinary position type, offset and client-version parameters. Its HTTP2xx check is not proof of persistence or propagation. The link is a moving branch; see amazon.md for the project's earlier research. Amazon's [Whispersync help](https://digprjsurvey.amazon.com/csad/help/node/GGFEXXS8Z7DPJSTN) describes a customer feature, not a third-party developer API.

### German marketplace

Flyleaf's regional profile uses Amazon.de sign-in/registration, `amzn_audible_ios_de` and retail marketplace `A1PA6795UKMFR9`. [Pinned Audible locale data](https://github.com/mkb79/Audible/blob/430a404796796694da437ac1832e6c0cb81e68d6/src/audible/localization.py) uses a different Audible DE marketplace ID. These profiles are not proven interchangeable. The bridge now implements coherent closed US/DE profiles, but live German acceptance and the observed400's cause remain unestablished.

### KOReader/kosync mapping

[KOReader's API definition](https://github.com/koreader/koreader/blob/master/plugins/kosync.koplugin/api.json) describes PUT `/syncs/progress` with document/progress/percentage/device/device_id and GET `/syncs/progress/:document`. This is a moving-branch reference; see kosync.md for repository protocol research.

An Amazon ASIN is not a KOReader document identifier. A Kindle position is not automatically an EPUB XPointer or fixed-layout page; percentages cannot reconstruct exact locators. Same-edition identity and format-aware conversion remain independent blockers even if native authentication succeeds.

## Risk and limits

Registration can create an account-visible device, including when the local result is ambiguous. Deleting local credentials does not revoke that device. Private API changes, account consequences and applicable regional terms require separate consideration. DRM/content access, auth/challenge bypass and attestation bypass are neither needed for this evidence review nor authorized. No content decryption, account actions, binaries or live requests were used.

## Recommended bounded next step

Prefer an **offline read-only evidence PoC**, not another guessed app identity:

1. Encode synthetic fixtures for the cited registration, signature and PDOC-read shapes, clearly labeled unverified.
2. Require explicit ASIN/document pairing and same-edition format-aware anchor mapping; fail closed on unknown locators.
3. Model latest/furthest position, backward movement, timestamps and conflicts separately.
4. Acceptance: reproduce the cited request/signature shapes using test keys only; reject malformed/ambiguous records; demonstrate supported synthetic anchor round trips. No network, registration, DRM/content access or writes.

A live read/write test is a separate authorization decision. A real bridge requires persistence rereads and observed propagation to an official second device, including backward movement and conflict cases. Neither HTTP200 nor successful registration is enough. No Android/iOS preference is recommended until a current complete native profile and write contract have evidence.
