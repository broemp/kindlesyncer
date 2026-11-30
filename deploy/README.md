# Artemis: one app, direct private Traefik, Compose-only folder

## Completed operational cutover, US/DE and diagnostics updates

The authorized **relay removal is deployed and runtime-accepted on Artemis**.
Exactly one healthy project container, `kindlesyncer-kindlesyncer-1`, now reaches
Traefik directly on the existing Docker bridge. The positively identified old
relay container was removed; no shared Nginx image or unrelated container was
removed. The accepted prebuilt candidate was reused without rebuilding.

Trusted HTTPS/UI/assets, login, Secure/HttpOnly/SameSite=Strict cookies, session,
CSRF/origin rejection and logout passed, then passed again after an app restart.
Public8443 returned404; host listeners18080/18081 were absent. The complete
protected DB/vault/key/admin tree remained content-/metadata-identical across
cutover and restart; native credentials were preserved. Only the external config's
`host` and `allow_container_network` JSON values changed. No provider requests,
registration START/COMPLETE, progress-feature tests or credential mutations ran.

The subsequent **US/DE candidate is also deployed**, after independent acceptance
`result:webui-validation#6` (93 top-level tests,227 subtests, race/vet, repeated
package tests, actual UI-handler tests and integrity review). This was an
**image-only update**: Compose, external config, network and shared route stayed
unchanged. The complete persistent tree again compared content-/metadata-equal
through update and restart, with no native-vault rewrite.

HTTPS-served HTML defaults to **Amazon.de — Germany**, with **Amazon.com — US**
selectable; HTML/CSS/JS bytes match the accepted source manifest. Actual existing
native status is `registered_unverified`, marketplace **`us`**: legacy credentials
normalize to US in memory only, not DE or a newly verified registration. Neither
Amazon DE live acceptance nor the cause of the earlier HTTP400 is established.

The latest **corrected diagnostics-only classifier** is also deployed and
runtime-accepted, after `result:webui-validation#8` (97 top-level tests,
237 subtests, race/vet, repeated tests and independent duplicate/depth probes).
A **fresh corrected image** was built from inputs matching the final accepted
manifest. The rejected earlier image was never promoted. This update changed no
UI, profiles, dependencies, vault behavior, Compose, config, route or topology.
Full persistent contents/metadata remained equal through update and restart.

For non-200, non-redirect registration responses, diagnostics inspect bounded
JSON in memory (16 KiB, depth128), rejecting duplicate keys throughout the input.
Only seven exact standard OAuth codes, the local `amazon_invalid_token` enum,
or `unknown` can appear as `upstream_reason` in rejected-completion logs. No raw upstream body, URL or
credentials are retained or logged. This cannot recover the previous response;
private-endpoint codes may remain `unknown`. **No actual400 cause or DE success
has been established or tested by deployment.**

The endpoint-specific extension is now deployed after independent acceptance
`result:webui-validation#9` (98 top-level tests,254 subtests, race/vet/build,
20 repeated package-test runs and focused review). **Only exact decoded
`InvalidToken` at `response.error.code` maps to local `amazon_invalid_token`.**
Other paths/variants/conflicts fail closed; public guidance remains generic.
The extension was freshly built from the accepted snapshot and promoted as an
image-only update. UI/profiles/dependencies/vault, Compose/config/route/network
remained unchanged. Opaque persistent contents/metadata compared equal after
update and after one controlled restart; no registration/provider/account actions
were issued. This is a diagnostic label, not proof of token expiry or root cause.

Target URL remains **https://kindlesyncer.broe.me**. Local DNS **10.0.0.200** resolves
it to **10.0.0.2**; public ingress must remain404. See LOCAL_TRAEFIK.md.

## Deployed architecture — no relay or host-published application port

```text
local client -> trusted TLS10.0.0.2:443 [https + existing private allowlist]
  -> existing file-provider router kindlesyncer-local
  -> http://kindlesyncer-private-backend:18080
  -> single scratch app on external Docker bridge traefik
```

The Compose project has exactly one service, `kindlesyncer`. It joins the existing
external `traefik` bridge with unique DNS alias **kindlesyncer-private-backend**.
There is **no relay, `network_mode: host`, `ports`, secondary listener or automatic
Docker-provider route**. `traefik.enable=false` remains: the scoped file-provider
service points directly to that alias. The bridge is shared with existing apps,
not a claim that other containers on it cannot reach the backend; admin auth and
origin/CSRF protections remain required.

The application binds **0.0.0.0:18080 inside its container**, not on Artemis's host.
`allow_container_network: true` is a deliberately explicit JSON opt-in:

- Ordinary/default configuration remains IPv4 loopback-only.
- Only IPv4 wildcard0.0.0.0 is additionally permitted by the flag; arbitrary LAN,
  public, IPv6, mapped-IPv6 and hostname bind targets remain rejected.
- Wildcard startup also requires a valid nonempty HTTPS
  `KINDLESYNCER_PUBLIC_ORIGIN`; an origin alone does not enable wildcard binding.
- The server revalidates this policy even for programmatically constructed config.
- This cannot detect Docker publishing/host networking. **Never add host networking
  or a published port** to this deployment. The explicit opt-in is not a firewall.
- Forwarded headers do not establish the trusted origin. Existing exact Host/Origin,
  Secure/HttpOnly/SameSiteStrict cookie and CSRF behavior is unchanged.

The Dockerfile stays **FROM scratch** with numeric UID/GID10001, read-only root,
CA bundle, private state, `/tmp` tmpfs, dropped capabilities and no-new-privileges.
Its own credential-free healthcheck still requests **127.0.0.1:18080/health inside
the container**; IPv4 wildcard binding includes that loopback interface. No shell,
wget or package manager is required. No healthcheck URL restriction was relaxed.

## Compose-only layout and existing private state

`/mnt/apps/v2/services/kindlesyncer` must continue to contain exactly:

```text
compose.yaml
```

No hidden files, source/build context, `.env`, data, keys or config are placed there.
The deployed Compose uses only a prebuilt accepted image, `pull_policy: never`,
absolute state binds and an absolute raw `env_file`; it has no build section.

Existing paths remain:

```text
/mnt/apps/v2/state/kindlesyncer/          0700 broemp
  admin.env                             0600 broemp; unchanged admin token
  data/                                 0700 UID/GID10001; entire persistent tree
    observer.sqlite3                    DB and SQLite sidecars
    observer.sqlite3.credentials        encrypted vault, if present
    ...                                 preserve all unrecognized state files
  secrets/                              0700 UID/GID10001
    master.key                          0600 UID/GID10001; exactly32 raw bytes
  config/                               0700 broemp
    config.json                         0644; existing config patched narrowly
```

**All real native/provider credentials, vault, database, key and admin secret must
remain byte-/metadata-equivalent across the cutover.** Never replace data with a
sample, delete native credentials, regenerate the key, rerun bootstrap or create
registration transactions as a deployment test.

`deploy/config.json` remains the safe loopback default baked into the image.
`deploy/config.bridge.json` is a **new-install bridge example only**. During the
existing Artemis cutover, atomically edit only `host` to0.0.0.0 and add
`allow_container_network: true` in the external config.json, preserving all other
fields/book mappings. **Do not copy the empty-books example over real config.**

The obsolete Nginx config is no longer active or mounted. It was moved to the
private transaction directory as `retired-nginx-relay.conf`. No other service's
Nginx/container/config was removed.

## Actual acceptance evidence

- Image: `sha256:204a8e659c425c7b49520681e83f94efd5da949f9938f09180bef6b9f6f650d2`
- Image size: **10,947,776 bytes**; stopped-container create/export confirmed static
  amd64 ELF, CA bundle, and no shell/wget/package manager. Inspection containers
  were removed without starting them or mounting real state.
- Production **25-file** manifest SHA-256:
  `6e364f3ecd754bea5f1ba24b0ec7dcbacfdd64f820b148874398d385224a7d1e`.
  All production inputs matched
  `/tmp/kindlesyncer-private-reason-validation.zns6yK/before.sha256`, including
  the endpoint-specific classifier; transferred receipt hashes were verified
  before the fresh build.
- App container ID:
  `a1fbe5360b931681ac058692919d26e7a6b06682cf303fd2aa46c119bacffb3a`.
- Removed relay ID:
  `c160fcea9ef123bb2550a61e785eae175c80f73b429b4f7e16f6fcd8941a0f18`.
- Exactly one project container, bridge `traefik`, unique alias
  `kindlesyncer-private-backend`, no published ports or host networking, unchanged
  hardening/private mounts and credential-free internal loopback health.
- Project folder contains exactly `compose.yaml`; no hidden files or docs.
- Only the owned backend changed to the direct alias. The private HTTPS router,
  allowlist, certificate and unrelated shared configuration stayed unchanged.
- Current private `acceptance.json`, mode0600 secret-free `update.log`, `update.py`,
  final-validator and production manifests, source archive and build log remain at
  `/mnt/apps/v2/maintenance/kindlesyncer/private-reason.ctvISGVi/`.
  The operational log scan checked both stdout and stderr without printing secrets.
- Current rollback tag `kindlesyncer:rollback-pre-private-reason` preserves the
  previous corrected-classifier image:
  `sha256:99227e4d9bf98945e034747b7bbff3a1099ab781180635e0339cd305517130d3`.
- The current temporary context `build-private-reason.XGCaqcpB` was removed only
  after successful runtime acceptance and exact25-file hash/name/directory checks.
  Previous corrected-classifier evidence remains at `reason-corrected.5l6ZwdEj/`
  under the same maintenance root.
- Historical US/DE acceptance remains at `regional-update.9ea9jo8q/`; rejected
  diagnostic-stage evidence remains at `reason-update.8m2ZZ4ZX/`, both under the
  same maintenance root. Original relay-removal backups and retired config remain
  under `/mnt/apps/v2/maintenance/kindlesyncer/direct-network-cutover/`.
- Both `build-reason-corrected.eLsIOvAW` and stale `build-reason.zPh2gEFv` were
  removed after successful deployment and separate exact **25-file** manifest,
  filename and directory verification. Earlier build contexts were already removed.
- Rejected image
  `sha256:7b982d4c5695d78104f12717192502a4fa65227ed1e58970f08a17fce39f9463`
  was removed by exact image ID only after verifying its sole expected tag, no
  digest references and no container users. No force or broad cleanup was used.

See LOCAL_TRAEFIK.md for the scoped route helper, DNS caveat and recovery procedure.
No public route, DNS, TLS, firewall, global allowlist or unrelated service changed.

## Post-acceptance operational commands

The accepted deployment is running. Routine commands (do not dump environments):

```sh
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=10 artemis
cd /mnt/apps/v2/services/kindlesyncer
docker compose --project-name kindlesyncer config --quiet
docker compose --project-name kindlesyncer up -d --no-build --pull never \
  --wait --wait-timeout 120 kindlesyncer
docker compose --project-name kindlesyncer ps
docker compose --project-name kindlesyncer logs --tail 100 kindlesyncer
```

A missing image is a blocker; never build or copy sources into this folder. Build
accepted sources in a private off-folder temporary directory under maintenance,
use a separate candidate tag, verify its source manifest/image, then switch only
following explicit acceptance. Clean only that identified temporary build context.
No GitHub repository/run/GHCR publication is implied by a local image tag.

Stop only this app without removing state:

```sh
docker compose --project-name kindlesyncer stop kindlesyncer
```

Use `config --quiet`, never plain interpolated config/environment dumps, shell
tracing, token/key output, secret-bearing URLs/arguments or shared recordings.
The admin token remains in the external **admin.env**, not in the Compose folder.

## Verification and recovery requirements

After accepted cutover verify one app container, no old relay container, external
bridge/unique DNS alias, no host/published ports, unchanged hardening/private bind
paths, and the app's in-container loopback binary healthcheck. Host listeners18080
and18081 must both be absent. Test trusted HTTPS health/UI/assets, unauthenticated
API401, login/Secure cookies/session/CSRF/logout, and public8443 still404. Do not
perform provider reads/tests, registration START/COMPLETE or credential mutations.
Restart the app once and compare DB/vault/key/admin contents/metadata in memory,
printing only equality booleans, never secrets or secret hashes.

The cutover must retain private backups of the **old external config.json as well
as old Compose and exact owned router/service entries**. The **pre-direct-network**
image rejects allow_container_network: rolling that image back alone is invalid.
See the transactional restoration sequence in LOCAL_TRAEFIK.md. The current
diagnostics update uses `kindlesyncer:rollback-pre-private-reason`, which supports
the unchanged bridge config. Its bounded recovery is image-only, never a state
restore. The historical US/DE rollback tag is `kindlesyncer:rollback-pre-regional`. Do not restore an entire shared Traefik backup over unrelated changes or
replace any real credential state.

The earlier Compose-only layout archive remains at
`/mnt/apps/v2/maintenance/kindlesyncer/compose-only-migration/`. It is historical
recovery material, not permission to restore relative state paths blindly.
Route helpers live outside the service folder at
`/mnt/apps/v2/maintenance/kindlesyncer/routing/`. Legacy bootstrap is explicitly
disabled unless separately opted in and must never run on this existing state.
