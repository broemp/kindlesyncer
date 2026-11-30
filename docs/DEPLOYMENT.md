# Verified Artemis deployment

## Access and current topology

Open **https://kindlesyncer.broe.me** on the local network. Local DNS **10.0.0.200** resolves it to **10.0.0.2**; no AAAA record is used. The existing trusted certificate covers `*.broe.me`. Login uses the unchanged admin token in private `/mnt/apps/v2/state/kindlesyncer/admin.env`; never put it in chat, URLs, command arguments or shared recordings.

```text
local browser -> Traefik private https:443 + existing private-IP allowlist
              -> http://kindlesyncer-private-backend:18080
                 [one app container on external Docker network traefik]
```

**The relay container is removed.** Exactly one project container remains: `kindlesyncer-kindlesyncer-1`. There is no host networking, published application port, or host listener on18080/18081. Public/external ingress8443 remains404. The shared bridge is not an isolation boundary against its other containers; application authentication remains mandatory.

Standalone defaults remain loopback-only. Production explicitly sets `host: 0.0.0.0`, `allow_container_network: true` and the valid HTTPS `KINDLESYNCER_PUBLIC_ORIGIN`. Wildcard opt-in permits only IPv4 wildcard, not arbitrary LAN/public addresses, IPv6, mapped addresses or hostnames. Server construction rechecks the policy. Host/Origin validation and Secure cookies do not trust forwarded headers. Loopback healthchecking runs **inside** the container, not on the host.

## Compose-only layout

`/mnt/apps/v2/services/kindlesyncer/` contains exactly **compose.yaml**, including no hidden files. It uses a prebuilt image with `pull_policy: never`, no build section or source context.

```text
/mnt/apps/v2/services/kindlesyncer/compose.yaml
/mnt/apps/v2/state/kindlesyncer/
  admin.env
  data/                  # entire DB/vault/sidecar tree
  secrets/master.key
  config/config.json
/mnt/apps/v2/maintenance/kindlesyncer/
  compose-only-migration/ # initial preservation/archive evidence
  direct-network-cutover/# scoped backups, executed script, acceptance.json
  routing/               # scoped file-provider helper/fragment
  operations/            # deployed deployment instructions
```

State/config parent directories are0700; admin.env is0600, owned by broemp. Entire data/secrets trees retain0700 and UID/GID10001. The master key remains exactly32 raw bytes,0600, UID/GID10001. Config is nonsecret0644. The inactive relay config was moved into private maintenance material, not left mounted or active.

## OIDC candidate verification (not deployed)

The optional OIDC/per-user candidate was independently built off-folder as `kindlesyncer:oidc-validation-zkpkb7sy`, image `sha256:474ec56d8d84884ca2ecc4b1173079291ec5f693a5c9f331a096750dddfc5809`,12,229,800 bytes. All31 transferred production inputs matched receipts (manifest `0c962bd01f6409ec8582063f8acb163fd35094466896e51868f6bf4a83112099`). Refreshed builder and binary are Go1.27.4; scratch export confirmed static amd64, CA roots and no shell/package manager. A disposable network-none/nonroot/read-only/tmpfs-only container with a dummy admin token passed legacy health checks; all temporary containers and the exact verified context were removed. No live OIDC/provider account or production state was used. Evidence is private under maintenance/kindlesyncer/oidc-image-verification.zKpKb7sY.

Production at that read-only check was a newer image `sha256:edf602b0f7d8247fe04412b74a3869c583edb135f205c3af62f9750d13125115`, not promoted by this feature work. Its container/image/start time/restart count/active tag stayed unchanged. The older accepted identity below is historical, not a claim about the current live image. This work has not switched authentication mode or configured Authelia. Real issuer/client/private-secret settings, explicit legacy ownership and final source acceptance precede activation; see AUTHENTICATION.md.

## Prior accepted deployment identity (historical)

- Image: `kindlesyncer:local`
- Image ID: `sha256:204a8e659c425c7b49520681e83f94efd5da949f9938f09180bef6b9f6f650d2`
- Size: **10,947,776 bytes**, approximately10.4MiB
- Production-input manifest SHA-256: `6e364f3ecd754bea5f1ba24b0ec7dcbacfdd64f820b148874398d385224a7d1e`
- Container ID: `a1fbe5360b931681ac058692919d26e7a6b06682cf303fd2aa46c119bacffb3a`
- Network/alias: `traefik` / `kindlesyncer-private-backend`

Scratch export confirmed static amd64 binary, CA bundle, no shell/wget/package manager. UID/GID10001, read-only root, bounded tmpfs, dropped capabilities, no-new-privileges and private mounts remain in place. Healthcheck invokes `/usr/local/bin/kindlesyncer --healthcheck-url http://127.0.0.1:18080/health` without credentials. Builds occur only in private off-folder temporary staging; the manifest-verified25-file regional build directory and inspection containers were removed after acceptance.

## Actual acceptance

The latest endpoint-specific diagnostic extension passed independent98 top-level+254 subtests, full race/vet/build and20 focused repetitions. It adds only exact InvalidToken at response.error.code as local amazon_invalid_token, without an expiry diagnosis. All69 accepted inputs/25 production transfer files matched; image-only deployment and restart passed HTTPS/assets/login/session/CSRF/logout/public404/internalhealth checks. One app/no relay/no published ports and compose-only root remain. Opaque persistent contents+metadata, vault, Compose/config/route/network unchanged; no provider or registration requests. Exact verified staging cleanup passed. Current rollback tag is kindlesyncer:rollback-pre-private-reason. Private evidence: `/mnt/apps/v2/maintenance/kindlesyncer/private-reason.ctvISGVi/`. This is diagnostic coverage, not a confirmed fix or explanation of earlier400.

The latest diagnostics-only image was rebuilt from the corrected independently accepted snapshot (97 top-level+237 subtests, race/vet/static build/20 repetitions and global duplicate-key/depth probes). All69 accepted inputs and25 transferred production files matched manifests; the rejected stale image was never promoted and was removed after exact ownership checks. Actual HTTPS/assets/auth/session/CSRF/logout/public404, one-container/no-relay/no-ports and restart persistence passed. Whole protected-state contents/metadata and Compose/config/route/network stayed unchanged, including no vault rewrite. Both exact25-file temporary contexts were verified then removed. Private evidence: `/mnt/apps/v2/maintenance/kindlesyncer/reason-corrected.5l6ZwdEj/`. Immediate rollback tag is `kindlesyncer:rollback-pre-reason`, preserving the prior regional image. No real registration/provider requests were made. Only seven exact standard OAuth reason codes may enter logs; private endpoint reasons may remain unknown.

The subsequent US/DE regional image update passed independent93 top-level+227 subtests, race/vet/format,20 registration/connect repetitions, JS actual-handler/status tests and static amd64 build. All25 production inputs matched the final validation manifest. This was image-only: Compose, external config, network and shared route stayed unchanged. HTTPS health/assets/login/session/CSRF/logout, public404, one container/no relay/no ports and restart persistence all passed. Served HTML defaults to Germany with US selectable, and HTML/CSS/JS matched accepted inputs. Complete protected state contents/metadata stayed unchanged; the native vault was not rewritten. Existing safe status reads registered_unverified / marketplace=us (legacy interpretation), not German registration success. No registration or provider calls were performed. Private evidence: `/mnt/apps/v2/maintenance/kindlesyncer/regional-update.9ea9jo8q/`. That regional milestone's rollback tag `kindlesyncer:rollback-pre-regional` preserves the previous direct-bridge image. Only the exact manifest-verified25-file staging context was removed.

The combined direct-network/logging/UI patch passed independent **83 top-level tests +190 subtests**, race/vet/format, JS syntax/status tests, nine scoped route-helper tests, normalized Compose checks and static build/help. All inventoried inputs stayed unchanged.

Trusted local HTTPS acceptance passed before and after an application restart: health/UI/assets200; login/session APIs; Secure/HttpOnly/SameSiteStrict cookies; missing-CSRF, wrong-Origin and cross-site rejection; logout/session invalidation; new saved-credentials-only copy. Public8443 stayed404. Internal loopback health, unique bridge alias, one project container, absent old relay, no published ports/host network/host listeners all passed.

Full protected DB/vault/key/admin contents, identities and metadata remained unchanged, including the user's native credentials. Secret scanning includes stderr, where Go logs are emitted. No provider requests, registration START/COMPLETE or native-progress tests were performed during this cutover. The earlier synthetic invalid-URL completion had verified safe typed `registration_url_invalid` without contacting Amazon. None of these checks establishes live progress compatibility.

## Operations and rollback

View safe registration outcome logs:

```sh
cd /mnt/apps/v2/services/kindlesyncer
docker compose --project-name kindlesyncer logs --tail 100 kindlesyncer
```

The scoped transaction evidence is private under `maintenance/kindlesyncer/direct-network-cutover`, including acceptance.json, mode0600 cutover.log, executed script and old external config/Compose/owned-route backups. The pre-direct image is tagged `kindlesyncer:rollback-pre-direct`.

**Image-only rollback is invalid:** older code rejects the new config field and expects the previous topology. A rollback must stop the project and restore the corresponding external config, Compose, image and exact owned router/service entries together. Never restore/replace DB, vault, master key or admin secret; never restore unrelated shared Traefik configuration wholesale. See [detailed operations](../deploy/LOCAL_TRAEFIK.md). Do not rerun first-time bootstrap.

Registration now stores credentials and clearly reports that native progress reading is not implemented. Cloud Reader is separate. Bidirectional mapping/writes remain unimplemented. The source is now pushed to https://github.com/broemp/kindlesyncer on main. GitHub Actions results and GHCR publication are not yet confirmed; the current Artemis runtime remains the separately accepted locally built image.
