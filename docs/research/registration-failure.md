# Registration completion failure investigation

## Report and limits

User reported the deployed message `experimental registration failed; begin again to retry`. That message collapses local landing-URL validation, network/timeout, upstream rejection, response-schema and private-key validation errors. It does **not** establish a cause. No real URL, authorization code, request/response, token or account identifier was supplied or collected.

A local failure after an upstream success can leave an Amazon account device registered. Check the Amazon device list before another attempt; do not infer remote failure from a local error. No automatic retry is appropriate.

## Endpoint-specific diagnostic follow-up

A later sanitized completion still showed HTTP400 and upstream_reason=unknown. The current logs cannot recover the discarded historical response or identify its cause. Do not copy/persist user-provided landing URLs, account identifiers or authorization codes into logs, fixtures, reports or Git.

Public reports [ioBroker.alexa2#1380](https://github.com/Apollon77/ioBroker.alexa2/issues/1380) and [alexa-cookie#190](https://github.com/Apollon77/alexa-cookie/issues/190) document exact `InvalidToken` at `response.error.code` for `/auth/register`. These concern Alexa clients and are not an official error taxonomy or a diagnosis of this app's400. The independently validated and deployed narrow extension adds only that exact path/value as the fixed local reason `amazon_invalid_token`; other paths/values/conflicts remain unknown. No upstream free-text message or body is retained. The public guidance remains generic—this label does not by itself establish expiry, reuse or verifier mismatch. No profile/header substitution or automated account retry is justified by these reports.

## Follow-up: actual HTTP400 and German account

After safe logging deployment, bounded read-only production logs showed registration_start/registration_started/http_status=200/upstream_status=0, then registration_complete/registration_upstream_rejected/http_status=502/upstream_status=400. Amazon returned400; the502 is local mapping. No response body or user authorization material was retrieved. The user confirmed Amazon **.de** and a **fresh Start registration** attempt. The deployed implementation at that point was US-only, so German support was a real missing capability and region/profile incompatibility was plausible, but400 alone did not prove it. The coherent German candidate below was subsequently resolved from pinned source; its implementation subsequently passed independent93 top-level+227 subtests/race/vet/JS review and was deployed with full state-preservation/restart/HTTPS acceptance. No live German registration was performed, and the400 cause remains unknown. Do not change PKCE, DER handling or mix arbitrary marketplace constants to guess at the cause. No automatic retry or live account action.

## Source-backed findings

Pinned source comparison:

- [Flyleaf authentication](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleDeviceAuth.swift)
- [Flyleaf signer](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/ADPSigner.swift)
- [Audible login](https://github.com/mkb79/Audible/blob/430a404796796694da437ac1832e6c0cb81e68d6/src/audible/login.py)
- [Audible locales](https://github.com/mkb79/Audible/blob/430a404796796694da437ac1832e6c0cb81e68d6/src/audible/localization.py)

1. **Concrete mismatch:** the original app accepted PEM RSA keys only. Flyleaf's signer also accepts bare standard-base64 DER, with PKCS#1 or PKCS#8 handling. If Amazon returned DER, remote registration could have succeeded before local rejection. This is a plausible failure mechanism, not proof of this user's actual outcome.
2. Original app serial:22 base64url characters. Flyleaf uses32 uppercase hexadecimal UUID characters; Audible uses40 random alphanumeric characters. Aligning to the existing Flyleaf-derived profile is a compatibility adjustment, not a proven fix for the reported attempt.
3. PKCE agrees:32 random bytes encoded to base64url verifier, SHA-256 over that encoded string, base64url challenge. Do not change to hashing raw random bytes.
4. Client ID/scope and native registration JSON/response token paths agree with Flyleaf. Native device type is Audible iPhone prior art, not verified Kindle hardware.
5. US marketplace ID agrees with Flyleaf; Audible's own US marketplace ID differs. Do not mix profile constants without evidence. KindleSyncer app/device names and Go user-agent differ from Flyleaf, with unknown server significance.

Repository dates and author-reported outcomes are not proof this private profile works for the current account.

## Resolved coherent US/DE profile candidate

The selected baseline is Flyleaf's regional variant at commit `42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6`, including [regional domain mapping](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Support/Prefs.swift). The complete region-dependent set moves together:

| Field | US (preserved) | Germany (new) |
|---|---|---|
| Sign-in | `https://www.amazon.com/ap/signin` | `https://www.amazon.de/ap/signin` |
| Return/accepted landing | `https://www.amazon.com/ap/maplanding` | `https://www.amazon.de/ap/maplanding` |
| `openid.assoc_handle` | `amzn_audible_ios_us` | `amzn_audible_ios_de` |
| `marketPlaceId` | `ATVPDKIKX0DER` | `A1PA6795UKMFR9` |
| Registration POST | `https://api.amazon.com/auth/register` | `https://api.amazon.de/auth/register` |
| Cookie domain | `.amazon.com` | `.amazon.de` |

`pageId=amzn_audible_ios`, existing device metadata/app names, Go user-agent, PKCE, serial, auth schema, token types and extensions remain unchanged. Audible's DE ID `AN7V1F1VY261K` is a different source profile and is deliberately not mixed into this baseline. No source proves that changing region resolves this account's HTTP400.

The candidate binds a closed `us`/`de` selection to the private transaction; endpoints never come from pasted URLs or completion fields. Missing API selection remains US; the explicit UI selector defaults to DE for the current German user. Cross-locale URLs are rejected, stale UI starts are discarded, and original consent/session/single-use/expiry/redirect/TLS safeguards remain. Native marketplace is added only within the existing encrypted credential JSON: missing legacy field normalizes to US, unknown nonempty fields fail closed, loading performs no rewrite, and envelope v1/AAD stay unchanged. Existing credential material must be preserved during any later deployment. The candidate is now deployed after independent validation and state-preserving runtime acceptance. Existing native credentials retain legacy US interpretation without vault rewrite. No automated account action or retry was performed; native progress reading remains unimplemented.

## Assigned remediation

- Typed, sanitized error codes/messages for invalid landing URL/code, expired transaction, timeout/network, HTTP rejection, malformed/schema/missing token data, unsupported key encoding and storage failure.
- Bounded DER and PEM RSA support with fixtures for both PKCS#1 and PKCS#8.
- Source-matching32-uppercase-hex serial while preserving the rest of the researched profile.
- Explicit remote-side-effect warning after ambiguous requests or post-response validation/persistence failure.
- Tests for malicious secret-bearing transport errors and upstream fields; never reflect response bodies, landing URL/code, verifier, tokens, cookies or private keys.

The initial compatibility/diagnostic patch was implemented but failed independent acceptance: PKCS#8 parsing could ignore trailing DER data, with an initially padding-dependent negative fixture. Deterministic fixtures now reproduce concatenated-key and trailing-byte acceptance in bare and PEM encodings. Review additionally found that pem.Decode may skip a malformed leading block and that ambiguous HTTP5xx errors lacked remote-device warnings. The implementation now enforces one complete DER sequence, anchored single PEM block and conservative remote-device guidance. Deterministic pre-fix fixtures reproduced all parser issues; the fixed implementation passed 100 focused repetitions, full tests/race/vet, and reviewer closure. Fresh independent validation subsequently passed 70 top-level tests+155 subtests, race/vet/build and100 package repetitions; closure review was clear. The patch is deployed and healthy on Artemis. A synthetic invalid URL verified the specific safe error code `registration_url_invalid` without contacting Amazon. Actual Amazon registration acceptance remains a user-initiated live gate, not established by this patch. This validation issue is distinct from the user's original live failure; that cause remains unconfirmed. STATUS.md records actual implementation, revalidation and deployment progress. Real Amazon acceptance still requires a user-initiated attempt, never automated registration from the development/deployment tools.
