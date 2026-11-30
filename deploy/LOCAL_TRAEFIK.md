# Direct private Traefik routing — completed relay removal

## Status and unchanged access policy

**Authorized cutover executed; runtime acceptance PASS, including restart.**
The app's relay container was positively identified by current ID/image/project/
service labels, stopped and removed. One healthy scratch application now runs
on the existing external Docker bridge, with **no relay/shim, host networking or
host-published application ports**. The accepted prebuilt candidate was reused;
application source was unchanged and no rebuild was performed.

Private trusted HTTPS health/UI/assets/login/session/cookie/CSRF/logout passed
both before and after restart. Public8443 remained404. Internal loopback binary
health passed; there are no host listeners18080/18081. Real DB/vault/key/admin
contents and metadata compared equal in memory; native credentials were preserved.
The books-empty precondition was verified before restarting: no live provider,
registration START/COMPLETE or progress-feature tests were issued.

The later **US/DE image-only update** is also runtime-accepted after independent
validation `result:webui-validation#6`. Compose, external config, network and the
shared route were unchanged. HTTPS-served HTML/CSS/JS match accepted input hashes;
HTML defaults to DE and offers US. The actual existing native status is
`registered_unverified` with marketplace `us` (legacy normalization in memory,
**no vault rewrite**). Full persistent contents/metadata compared equal through
update and restart. No registration/provider calls were made; DE live acceptance
and the cause of the earlier HTTP400 remain unestablished.

The subsequent **corrected diagnostics-only image** is deployed after independent
acceptance `result:webui-validation#8` (97 top-level tests,237 subtests, race/vet,
repeated tests and duplicate/depth regression probes). It was freshly rebuilt from
`/tmp/kindlesyncer-reason-final.HZ3FLv/before.sha256`-matched production inputs.
The rejected earlier diagnostic candidate was never promoted. No UI, profile,
dependency, vault, Compose, config, shared route or topology change was made.
Trusted HTTPS/auth/session/CSRF/logout/public404 checks passed after update and
again after one restart; full persistent contents/metadata were unchanged.

The classifier bounds non-200, non-redirect JSON reads to16 KiB plus one sentinel
byte, rejecting over-limit input before classification, with depth128 and
duplicate-key rejection throughout. Rejected-completion
logs can include only a closed OAuth reason, the local `amazon_invalid_token`
enum or `unknown`; raw upstream text is never logged. Both application stdout and stderr passed the operational
secret/schema scan. No registration/provider calls were issued. The classifier
cannot recover the old response; private-endpoint codes may yield `unknown`, so
neither the previous400's cause nor DE acceptance is established.

Current image ID/size,25-file manifest and container ID are in deploy/README.md.
The latest endpoint-specific extension is also deployed after acceptance
`result:webui-validation#9` (98 top-level tests,254 subtests, race/vet/build,
20 repeated package-test runs and focused review). Only exact decoded
`InvalidToken` at `response.error.code` maps to local `amazon_invalid_token`;
variants/other paths/conflicts remain `unknown`. Public guidance is unchanged;
this is not an expired-token diagnosis or evidence of the user's failure cause.
No protocol, profile, vault, UI, dependency or topology/config change was made.

The current private transaction is
`/mnt/apps/v2/maintenance/kindlesyncer/private-reason.ctvISGVi/`:
`acceptance.json`, mode0600 secret-free `update.log`, `update.py`, source/validator
manifests, source archive and build log. The fresh25-file build matched
`/tmp/kindlesyncer-private-reason-validation.zns6yK/before.sha256` and transferred
receipt hashes. Scratch create/export passed and its stopped inspection container
was removed. HTTPS/assets/auth/session/CSRF/logout/public404 and opaque persistent
contents/metadata equality passed after update and again after one restart;
Compose/config/shared route/network were unchanged and no vault was rewritten.
No provider/registration/account actions were issued. The previous response cannot
be recovered and DE acceptance remains unestablished.

`kindlesyncer:rollback-pre-private-reason` retains the previous corrected-classifier
image. Current `build-private-reason.XGCaqcpB` was removed only after acceptance
and exact25-file hash/name/directory verification. Earlier corrected-classifier
evidence remains at maintenance `reason-corrected.5l6ZwdEj/`; both its corrected
and rejected temporary build contexts were previously removed only after verifying
their separate exact25-file manifests. The rejected image was removed by exact ID after confirming its only
expected tag and absence of other digest references/container users. Its rejection
evidence remains at maintenance `reason-update.8m2ZZ4ZX/`; earlier US/DE evidence
remains at `regional-update.9ea9jo8q/`.

Historical relay-removal transaction evidence and scoped rollback material remain
outside the service folder at
`/mnt/apps/v2/maintenance/kindlesyncer/direct-network-cutover/`:
`acceptance.json`, secret-free mode0600 `cutover.log`, `cutover.py`,
`source.manifest.sha256`, original Compose/external config/helper/owned route, and
`retired-nginx-relay.conf`. Do not print private config or shared backup contents.

Browser URL remains **https://kindlesyncer.broe.me**. Existing split DNS10.0.0.200
returns10.0.0.2 and no AAAA answer. Public resolvers return the public gateway,
where this hostname must remain unrouted. Browser Secure DNS/VPN DNS can bypass
local resolution: correct the client DNS instead of opening a public route.
Artemis itself uses public DNS, so verification uses the private IP with the real
hostname for TLS SNI/Host; never `--insecure`/`-k`.

Verified existing wildcard certificate covers *.broe.me and broe.me. Local
entrypoint **https=:443** has existing `securityHeaders@file` and
`local-ipwhitelist@file`, with127.0.0.1/32,10.0.0.0/22,172.18.0.0/16. Public ingress
is the distinct **external-https=:8443**. Neither entrypoint/default middleware,
DNS, certificate, firewall nor an unrelated service is changed by this task.

## Direct backend

```text
private client -> TLS10.0.0.2:443 [https + private allowlist]
  -> router kindlesyncer-local [ONLY https]
  -> service http://kindlesyncer-private-backend:18080
  -> one scratch app container on external bridge traefik
```

The DNS alias **kindlesyncer-private-backend** is uniquely owned by
`kindlesyncer-kindlesyncer-1` on the existing `traefik` bridge. Traefik joins that network. No fixed app IP or
host-gateway proxy is needed. The app remains `traefik.enable=false`: the
file-provider route/service is explicit and local-only, avoiding the Docker
provider's local/public default rule. The existing router, TLS and private
allowlist stay exactly unchanged; **only the owned backend service URL changes**.

App-only Compose joins external network traefik with the unique alias. It has no
`ports`, `network_mode`, relay service or relay config mount. The container-only
listener is0.0.0.0:18080. Docker's shared bridge is not an isolation claim against
other attached containers; admin token/session and exact origin/CSRF protections
remain required, and no port is published to the host/LAN.

## Explicit bind opt-in and safe defaults

Ordinary/default configurations remain IPv4-loopback-only. The new optional JSON
boolean **allow_container_network** defaults false and permits only IPv4 wildcard
0.0.0.0, not arbitrary specific LAN/public IPs, IPv6, mapped addresses or hostnames.
Wildcard startup also requires a valid nonempty HTTPS
**KINDLESYNCER_PUBLIC_ORIGIN=https://kindlesyncer.broe.me**. Merely setting that
origin does not opt into wildcard binding. The server revalidates the policy even
when Config is supplied programmatically; credentials lookup rejects an incomplete
wildcard setup. Forwarded headers are not trusted.

This setting cannot inspect Docker network/publishing configuration. It is safe
here only because the explicit deployment invariants are **bridge only, no host
network, no published ports**. Do not use the opt-in to publish plaintext HTTP.

`deploy/config.json` remains the loopback-safe default baked into the scratch
image. `deploy/config.bridge.json` is a new-install example, not a replacement for
real user configuration. For Artemis, patch only these external JSON fields:

```json
{"host":"0.0.0.0","allow_container_network":true}
```

Preserve every other setting/book mapping. Never replace DB/vault/key/admin.env
or real native credentials. The app healthcheck stays credential-free and requests
**http://127.0.0.1:18080/health inside the container**. No shell/wget/package manager
is added and no healthcheck loopback restriction is weakened.

## Reproducible scoped route helper

Source artifacts:

- compose.yaml — one app, prebuilt-only, absolute external state, external bridge.
- deploy/config.bridge.json — explicit bridge example; safe baked default separate.
- deploy/traefik-local.yaml — desired exact local router/direct DNS service.
- deploy/traefik-local.py — scoped atomic migration/removal/recovery helper.
- deploy/traefik_local_test.py — offline fixtures, no Docker/SSH execution.

Helpers are deployed only outside the Compose folder, under
`/mnt/apps/v2/maintenance/kindlesyncer/routing/`. The shared watched file remains
`/mnt/apps/v2/core/traefik/dynamic.yml`; Traefik watches its directory-backed file.

The installed helper's `check` validates topology and the owned direct service
without writing; the deployed app now has alias_ready=true. Mutation requires
the accepted bridged app to own the alias uniquely and verifies its Compose
project/service identity. Unknown aliases, ambiguous ownership, changed markers,
unexpected owned routes or public entrypoints fail closed.

```sh
# Read-only check of the installed helper/fragment outside the service folder:
python3 /mnt/apps/v2/maintenance/kindlesyncer/routing/traefik-local.py check

# Idempotent scoped migration; already completed, not needed for routine startup:
sudo -n python3 /mnt/apps/v2/maintenance/kindlesyncer/routing/traefik-local.py migrate-direct
```

`migrate-direct` accepts only the exact known legacy or desired service, preserves
the router, all unrelated parsed content and permissions, detects concurrent edits,
and atomically replaces only the watched file. It creates a private mode0600
pre-cutover backup `.kindlesyncer-dynamic.before-direct-network.yml` beside the
shared file. That backup remains on Artemis; never print/transfer its contents.
The older `.kindlesyncer-dynamic.before-local-route.yml` backup is untouched.
No Traefik restart, public route, global defaults or firewall change is needed.

## Completed cutover transaction and future execution constraints

The following bounded transaction was executed successfully. It is not a command
to repeat the one-shot script over the accepted deployment (its old-baseline
preconditions intentionally reject that). Private backups are retained for recovery.

1. Verify existing healthy project/images, expected old Compose/config/owned route,
   one Compose-only root file, strict SSH identity, bridge and alias availability.
   Check no concurrent writers/admin changes. Reuse the **accepted** candidate
   already built from verified production inputs in a private off-folder temporary
   context, under a separate tag. Carry the separately reviewed safe-logging/UI-copy
   patch unchanged. Verify manifest, stopped create/export static scratch contents
   and health CLI; do not rebuild an already accepted available image.
2. Create a new private maintenance transaction directory. Retain old image,
   original Compose, the **exact external config.json**, and exact owned router/
   service entries; preserve config permissions/owner. Do not archive or print
   credentials as source. Shared private config backup stays on the server.
3. Stop only kindlesyncer's existing app and old relay for a consistent snapshot.
   Compare the complete real DB/vault/key/admin state in memory. No native deletion,
   registration transaction, provider read/test or external auth attempt is allowed.
4. Atomically patch external config.json's two allowed bind fields, preserving all
   other JSON values. Atomically install the accepted one-service Compose file and
   tag the accepted candidate. Start only the app using prebuilt/no-build/pull-never
   and wait for its **inside-container loopback** healthcheck. Do not publish a port
   to work around failures. The stopped old relay must not remain running as a shim.
5. Run scoped migrate-direct after confirming the unique alias belongs to this app.
   Test trusted private HTTPS health/UI/assets/login, Secure cookies/session/CSRF/
   logout and unchanged public8443=404. Verify bridge membership/no PortBindings,
   no host networking, desired alias, nonroot/read-only/caps, no relay process and
   **no host listeners on18080 or18081**. Compare DB/vault/key/admin contents/metadata
   without displaying secrets or hashes. Restart once and repeat readiness/auth.
6. Remove only the positively identified stopped kindlesyncer relay container, not
   other Nginx or unrelated containers/images. Retire its nonsecret config into the
   private transaction archive; no relay config remains mounted or active. Preserve
   all data/admin/master/vault files and the shared original backup. Clean only the
   exact temporary build context. Verify root contains exactly compose.yaml.

The retained **old rollback image** does not understand allow_container_network;
the deployed accepted image does. Mixing old image/new config fails startup.
A successful image build alone is not runtime or cutover acceptance. This cutover
also completed runtime and restart acceptance; only its verified exact temporary
24-file build context was removed afterward.

## Failure recovery: image-only update versus historical network cutover

For the current diagnostics-only update, the retained
`kindlesyncer:rollback-pre-private-reason` image supports the unchanged bridge
config/Compose/route. The operational script stops the app and restores only the
previous image tag if acceptance fails, then starts only this service using
no-build/pull-never and checks health. It does not replace config, Compose, route,
DB, vault, key or admin state. Concurrent deployment/config changes block recovery
rather than being overwritten. The successful one-shot script is not a routine
startup command and rejects an already updated baseline.

The following complete-tuple recovery applies specifically to the **historical
relay-to-direct-network cutover**, not the later image-only update.

Retain the complete previous deployment tuple before changing any member. If the
new cutover fails, stop the partially started app and keep all real state untouched.
Restore **external config.json and Compose from their private backups using atomic
replacement**, preserving owner/mode, and restore only the backed-up owned service
URL/router—not an entire shared Traefik configuration. Perform these restorations
while affected containers are stopped; then restore the previous image and start
only the known previous project for explicitly authorized recovery. This is an
operational transaction, not a claim that multiple files and Docker changes can
be committed in one filesystem atomic operation.

The route helper provides `rollback-direct`, validating the private pre-cutover
owned entries and replacing only the direct owned backend with its prior value.
It never restores unrelated shared defaults/routes from the backup. If topology,
source config, alias or rollback state differs, stop and report rather than
silently broadening exposure. Never restore/overwrite DB, vault, master key or
admin.env during network/image rollback. An old-image-only rollback is invalid
because old code rejects the new JSON field.

The desired final state is still **no relay**. Recovery of the previously accepted
baseline is only a failed-cutover recovery step, not a replacement relay design;
report the failed removal rather than claiming success. Fresh owner authorization
controls further recovery if the expected baseline cannot be safely restored.

## Verification commands after acceptance

```sh
cd /mnt/apps/v2/services/kindlesyncer
docker compose --project-name kindlesyncer config --quiet
docker compose --project-name kindlesyncer ps
docker compose --project-name kindlesyncer logs --tail 100 kindlesyncer
# Both host ports must have no listener:
ss -ltn '( sport = :18080 or sport = :18081 )'
# CA-verifying HTTPS through private Traefik:
curl --fail --silent --show-error --resolve kindlesyncer.broe.me:443:10.0.0.2 \
  https://kindlesyncer.broe.me/health
# Still no public route:
curl --silent --show-error --output /dev/null --write-out '%{http_code}\n' \
  --resolve kindlesyncer.broe.me:8443:10.10.0.2 \
  https://kindlesyncer.broe.me:8443/health
```

Expected private health200, public404. A controlled remote script may read the
admin token into memory for login/CSRF/logout only; print only codes/booleans,
never token/cookie/CSRF/key/vault values or secret hashes. Do not initiate account
registration or credential mutations. Actual native registration, expiry and
native progress compatibility remain outside deployment acceptance.
