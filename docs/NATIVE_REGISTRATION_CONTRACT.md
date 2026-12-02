# Experimental native registration extension

This extends WEBUI_PLAN.md after source-backed follow-up research. Native registration is experimental and separate from Cloud Reader progress access. It may create a device on the user's Amazon account; UI must obtain explicit confirmation and explain local deletion is not remote deregistration. No unattended live Amazon registration during implementation/deployment.

## Package contract (`internal/registration`)

```go
type Doer interface { Do(*http.Request) (*http.Response,error) }
type Client struct { /* private */ }
type Transaction struct { /* private verifier/serial/clientID and bound marketplace; no JSON encoding */ }
type Marketplace string // only MarketplaceUS ("us") and MarketplaceDE ("de")
type Credentials struct {
 ADPToken string `json:"adp_token"`
 DevicePrivateKey string `json:"device_private_key"`
 AccessToken string `json:"access_token,omitempty"`
 RefreshToken string `json:"refresh_token,omitempty"`
 DeviceSerial string `json:"device_serial"`
 Marketplace Marketplace `json:"marketplace,omitempty"`
}
func New(client Doer) *Client
func ParseMarketplace(string) (Marketplace, error) // missing = legacy US; unknown nonempty = error
func (c *Client) Begin() (*Transaction, string, error) // legacy US wrapper
func (c *Client) BeginForMarketplace(string) (*Transaction, string, error)
func (tx *Transaction) Marketplace() Marketplace // only the safe bound enum
func (c *Client) Complete(ctx context.Context, tx *Transaction, landingURL string) (*Credentials,error)
```

Client supports two closed, static Flyleaf-derived regional profiles. Bind the selection immutably at Begin; completion obtains its expected host, endpoint and cookie domain exclusively from that transaction, never from the pasted URL or a completion selector. There is no arbitrary host/endpoint configuration or network profile discovery.

| Profile | Sign-in / landing host | assoc_handle | marketPlaceId | Registration POST | Cookie domain |
|---|---|---|---|---|---|
| `us` (legacy default) | `www.amazon.com` | `amzn_audible_ios_us` | `ATVPDKIKX0DER` | `https://api.amazon.com/auth/register` | `.amazon.com` |
| `de` | `www.amazon.de` | `amzn_audible_ios_de` | `A1PA6795UKMFR9` | `https://api.amazon.de/auth/register` | `.amazon.de` |

Sign-in uses exact HTTPS `/ap/signin`; accepted pasted URLs require exact HTTPS `/ap/maplanding` on the selected host and exactly one nonempty `openid.oa2.authorization_code` (not bare `authorization_code`). Cross-profile hosts return sanitized `registration_marketplace_mismatch`; unsupported selections/marketplaces return `registration_marketplace_unsupported`. Never fetch the pasted URL. Reject userinfo, ports, fragments, duplicate parameters and malformed queries.

The coherent regional set follows pinned Flyleaf; do not substitute Audible's different DE ID `AN7V1F1VY261K`. Shared `pageId=amzn_audible_ios`, device/profile metadata, truthful KindleSyncer names, Go user-agent, token/extension requests, PKCE and serial generation stay unchanged. PKCE uses a random >=32-byte URL-safe verifier and S256 challenge; serials remain random32-uppercase-hex with the same encoded device client ID. Device type `A2CZJZGLK2JJVM` is Audible iPhone prior art, NOT verified Kindle hardware. Source references are in code/research notes; DE support is not proof of live acceptance or the cause of HTTP400. No raw error bodies, redirects, TLS relaxation, timeout/response-limit changes or retries.

Complete returns only parsed validated credentials; doesn't persist. Backend owns single-use expiry/session binding. Returned credentials must go only to encrypted vault, never browser response or logs. Require a nonempty native ADP token and a bounded valid RSA private key, accepting either a single anchored PEM block or strict standard-base64 DER in PKCS#1/PKCS#8 form. Require exactly one complete DER sequence with no trailing bytes; reject malformed leading/multiple PEM blocks, non-RSA material and oversized input. The original PEM-only contract was corrected after pinned Flyleaf signer evidence; see research/registration-failure.md. Tokens lifetime unknown; no TTL claims or automatic refresh/revocation in this increment. Native credentials are not sent to Cloud Reader.

## Additional backend/UI routes

- `GET /api/connections` gains `registration: { available:true, experimental:true, state:"not_registered|registered_unverified", message:"...", marketplace?:"us|de" }` and never native secrets. Cloud Reader's own state stays independent.
- `POST /api/amazon/registration/start` JSON `{ "confirm_device_registration": true, "marketplace":"us|de" }` returns `{ "transaction_id":"<random>", "login_url":"https://<selected-static-host>/ap/signin?...", "expires_in":600, "marketplace":"us|de" }`. Missing marketplace preserves legacy US; unknown values are rejected before Begin/exchange. UI explicitly offers Amazon.de Germany (default for the current German user) and Amazon.com US. It checks the returned profile, exact sign-in host and path, clears pending transaction/URL/link when selection changes, and ignores stale start responses.
- `POST /api/amazon/registration/complete` JSON `{ "transaction_id":"...", "landing_url":"..." }` consumes one authenticated-session-bound transaction (max age10min), calls native package Complete, stores encrypted native credentials, returns `{ "state":"registered_unverified", "message":"..." }`. Consume before exchange to prevent retries/replay. Limit active transactions and revoke in-memory on logout. Never return raw URL/code/errors. Registration state must not label existing Cloud Reader connection as successful.
- `DELETE /api/amazon/registration` removes local native credentials and transaction state, returns sanitized message explicitly instructing Amazon device management for remote revocation; never implies remote deregistration.

All mutations protected by existing admin auth/CSRF/origin. Native registration begin/complete require browser session (not unattached bearer) for reliable binding. UI starts in explicit optional 'Experimental device registration' details panel, clear consent, link opens Amazon with noopener/noreferrer, landing URL input paste manual (not password), then confirm submission. Display that device credentials were saved and a separate manual experimental PDOC probe is available, not 'connected' or a claim of successful native reading. Automatic native polling, conversion and writes remain unimplemented. Cloud Reader is separate and is not connected by registration; see NATIVE_PROGRESS_PROBE.md. The existing `registered_unverified` state value is retained for compatibility. Store transaction and CSRF only memory, clear pasted URL field after submit and on errors/logout.

## Native vault compatibility

Store `marketplace:"us|de"` only inside the existing encrypted native credentials JSON. Missing/empty legacy identifiers mean US; unknown nonempty identifiers fail closed on load and save. Normalize into a copy without altering token/key/serial material or caller-owned credentials. Loading does not rewrite the vault or perform remote operations. Existing AES envelope version1 and AAD `kindlesyncer credentials v1` are unchanged, and other saved provider credentials are preserved. Status exposes only the closed marketplace enum, never native secrets.

## Safe outcome logging

The standard application logger emits one `registration_start`, `registration_complete` or `registration_delete` outcome event per request that reaches the registration handler. Records contain only static event names, allowlisted local `code`, bounded numeric `http_status` and `upstream_status` (zero means unavailable). A successful completion is logged only after encrypted credential persistence, with `code=registration_credentials_saved credentials_saved=true native_progress_supported=false`. Storage failures and session/replay rejection are failure outcomes, never credential-save success. Status/session polls and authentication/CSRF rejections handled before this route do not emit registration outcomes.

Never log raw errors or messages, request/response bodies, URLs, headers, auth codes, session/transaction/device/account IDs, cookies, tokens, keys or credentials, even on success. These diagnostic events do not verify native progress access or trigger retries.

## Ownership

Provider registration agent owns internal/registration only. Backend agent owns vault and route integration. UI agent owns panel/assets. Lead owns docs and acceptance. Source evidence is result:auth-lifetime-research#2; recipients receive exact result via files.
