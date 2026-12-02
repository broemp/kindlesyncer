# Amazon document discovery and KOSync limits

## Chosen candidate

An explicitly requested **Amazon website PDOC catalog** can be attempted using the saved native registration's optional bearer refresh token. Audible implements refresh-token-to-website-cookie exchange; Flyleaf implements cookie-authenticated MYCD personal-document listing. Their combination is source-inferred, not live verified for this app/account/marketplace. It is not a supported official API or a native progress/sync capability.

Do not re-register, collect browser cookies/passwords, execute page JavaScript, or download books to try this path. The action must be explicit, tenant-scoped and read-only in purpose. Website cookies and CSRF tokens remain ephemeral server-side per action, never persisted, logged, returned or used to connect Cloud Reader.

## Pinned source contract

Sources:

- [Audible auth.py, cookie exchange](https://github.com/mkb79/Audible/blob/430a404796796694da437ac1832e6c0cb81e68d6/src/audible/auth.py#L125-L169)
- [Audible profile version](https://github.com/mkb79/Audible/blob/430a404796796694da437ac1832e6c0cb81e68d6/src/audible/_device.py#L1-L5)
- [Flyleaf CSRF discovery and PDOC listing](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleClient.swift#L301-L400)
- [Flyleaf headers/form builder](https://github.com/tldev/flyleaf/blob/42193e8e05fc54b60bc4ba28d5d78b99e9f6c9c6/Sources/Flyleaf/Kindle/KindleClient.swift#L41-L179)

Use the saved closed marketplace: US→www.amazon.com/.amazon.com, DE→www.amazon.de/.amazon.de. No caller-supplied origin, locale fallback or arbitrary credential forwarding.

1. Form POST to `/ap/exchangetoken/cookies` with `app_name=Audible`, pinned `app_version=4.60`, `source_token` from the saved refresh token, `requested_token_type=auth_cookies`, `source_token_type=refresh_token`, and the selected cookie domain. This is a token exchange, not registration. Missing refresh token is a local unavailable capability, not an instruction to register again.
2. Parse bounded strict `response.tokens.cookies`, a map from domains to arrays of string `Name`/`Value` objects. Accept only safely scoped selected-market cookies; reject malformed/ambiguous/unsafe data. No shared or ambient cookie jar.
3. Fetch HTML from the selected www origin, in pinned order: `/hz/mycd/digital-console/contentlist/pdocsAll/dateDsc/`, then `booksAll/dateDsc/`, then `/hz/mycd/myx`. At most three known page paths; no arbitrary URL follow. Only a valid non-challenge200 with missing CSRF may proceed to the next source-known path.
4. The source matches `csrfToken["']?\s*[:=]\s*["']([^"']+)["']`, then `name=["']csrfToken["']\s+value=["']([^"']+)["']`. It does not HTML-decode or JavaScript-unescape the capture; do not invent a decoding contract.
5. Form POST `/hz/mycd/digital-console/ajax`: `activity=GetContentOwnershipData`, `activityInput` containing the JSON below, and `csrfToken` from that same ephemeral session.

```json
{
  "contentType": "KindlePDoc",
  "contentCategoryReference": "pdocs",
  "itemStatusList": ["Active"],
  "showSharedContent": true,
  "fetchCriteria": {
    "sortOrder": "DESCENDING",
    "sortIndex": "DATE",
    "startIndex": 0,
    "batchSize": 1000,
    "totalContentCount": -1
  },
  "surfaceType": "LargeDesktop"
}
```

Use source-compatible browser UA/Accept/Accept-Language, correct fixed referers and optional `x-amzn-sessionid` from the scoped session-id cookie. A web-device session token is not obtained or required by this code path.

Accept a recognized root `items` array or `GetContentOwnershipData.items`, not contradictory alternatives. Extract only bounded ASIN/title strings. Explicit successfalse, wrong types, malformed/duplicate-key JSON, sign-in/challenge/redirect, missing CSRF and unknown schemas are errors, never an empty-library result. A recognized empty array means only no items returned by this method. First batch is **always potentially incomplete**; no pagination/completeness contract was established, even below1000 entries. Unsupported IDs must not be truncated or transformed into the current progress probe's10-alphanumeric input.

Security acceptance: verified TLS, rejected redirects at all stages, fixed hosts/paths, bounded total time/body/depth/cookie/item counts, secret-redacted formatting/errors, per-action cookie isolation, no automatic requests, one in-flight action/shared provider gate, generation/session checks before publication, no stored refresh-token mutation. Upstream401/403 are domain failures, not an app SSO logout. Never infer why Amazon rejected a request or bypass challenges.

## Why native metadata is not the primary PDOC picker

[Historical whispersync-lib](https://github.com/ptbrowne/whispersync-lib/blob/b9252c430bd3892a7641f9ee6e220d3e84f88b97/whispersync-client/src/parse.js#L6-L54) parses full/incremental syncMetaData XML (`response`, `sync_time`, `add_update_list/meta_data`, `ASIN`, `title`, `cde_contenttype`). Its fixture is EBOK, not demonstrated PDOC enumeration, and its old authentication headers differ from Flyleaf's signer. Flyleaf constructs a modern signed `todo-ta-g7g.amazon.com/FionaTodoListProxy/syncMetaData?item_count=5000` request but reports empty metadata on its fresh device. This supports a separately labeled experiment, not a reliable PDOC catalog or complete-library claim. Do not mix historical signing with the modern candidate.

## Why standard KOSync cannot supply ASINs

The pinned [KOReader API](https://github.com/koreader/koreader/blob/f748eaa9694297025e3968174bb4484d7d62a860/plugins/kosync.koplugin/api.json#L23-L53) defines PUT progress and GET progress for an already-known document. The [server handler](https://github.com/koreader/koreader-sync-server/blob/46ef6b84a3930b3f0265efac74899f2256c158f1/app/controllers/1/syncs_controller.lua#L195-L241) looks up that identifier; it does not enumerate books/titles or establish Amazon ASINs. Optional push metadata is not a portable enumeration API. Custom-server extensions are separate.

Existing KindleSyncer mappings can supply their explicitly paired ASINs locally. Never derive an ASIN from a KOSync hash, title, percentage or position. Library discovery does not solve same-edition pairing or native-to-KOReader locator conversion.

Evidence: result:discover-book-catalog#1, #2 and #3; no live calls, credential access or account actions were performed by research.
