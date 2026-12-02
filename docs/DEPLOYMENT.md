# Verified Artemis deployment

## Last verified baseline before the UI rollout

Before the UI rollout, commit `1bb8b0c41ef15dbab70e78bf21944097520c7cf8` was observed in healthy image `sha256:c3507d7f43ceff2b11af14caa762432be2b9c40ba0a664adbd785ac67ea0fa1b`. Both debug environment settings and the raw tmpfs are absent. The human confirmed catalog output and one manual 32-character PDOC progress read; this does not establish general compatibility or sync. This revision describes the Connections / Documents / Settings frontend; verify the running image to determine whether it includes those screens. Further provider or credential calls require authorization.

## Historical raw-capture deployment

Image `sha256:362dea1f123fc0e82c0b2acf4c9ae1e4d7bb28552f1b575505c9c2b56a6aa3d7`, tag `kindlesyncer:catalog-raw-validation-mxqahho1`, was observed healthy (12,418,216 bytes, Go1.27.4; 40-input manifest `8619dd8b926c406f105e6890e2ed8487ad8d9ad0ec654ede2fe0e866ad194a14`). Runtime auth/assets/health checks and synthetic live-tmpfs archive/filter passed. The RAW deadline configured for that rollout expired at `2026-12-01T20:10:19Z` without renewal. No production capture or provider action was performed in the rollout. Prior image `99142e…` is historical.

Only the Compose image, raw deadline and dedicated private tmpfs changed. Protected contents and all recorded security fields and xattrs matched except **exactly three forward read-atime advances**: admin.env and two tenant credentials/registry paths. The technical owner explicitly accepted this one-time cutover exception, not a blanket relaxation; admin.env was not edited and no state or atimes were restored. Authelia, routes and the `json-file` 10m × 3 logging configuration remained unchanged. Source review closed conditionally: non-atomic check/unlink risk is accepted, not fixed, relying on the verified exclusive namespace and read-only operator conditions in [operations](OPERATIONS.md#temporary-catalog-diagnostics).

This historical raw window expired; see the current deployment above and [chooser guide](AMAZON_DOCUMENTS.md).

## Historical image: manual native PDOC probe

The following record describes the prior rollout, not the current image.

Deployed image `sha256:5120d62360c28ba52638dc8b67c6e7b047baa2e2650fd24ef4b57e6ffa91c424`, tag kindlesyncer:native-probe-validation-qlwwsxnl, **12,262,568 bytes**, Go1.27.4 static scratch. Its 33-input manifest: `a955fcc2b9cd58f625a56a6dcc4cc35c44191d0ef3fd4cd592a99305e54b11a7`. Container `551e06ddf5bb7884170903a5bed2e37795fa31d2db2f3f70b69b2b357fa74d88`, started2026-11-30T18:03:09.1926195Z, healthy/restart0. Accepted source review, independent127 top-level+321 subtests/race/vet/modules/static amd64+arm64/fourNode/integratedTLS-OIDC-browser tests and exact local/remote source receipts precede rollout. Candidate was reused without rebuild/pull.

Open a fresh https://kindlesyncer.broe.me/ and SSO if prompted; existing device credentials are preserved, so **do not register again**. In the native-registration card, enter a Send to Kindle/PDOC ASIN and explicitly select **Read native progress (experimental)**. One in-flight and one attempt per60 seconds; no implicit startup/login/status/poll reads, no refresh/fallback and no progress writes. The raw decimal location is not yet a KOReader locator or sync. See NATIVE_PROGRESS_PROBE.md. Deployment performed no authenticated native probe; authorization/market compatibility remains for the user's explicit read.

Only Compose's image changed; app-only recreation, no Authelia/client/secret/auth/route changes. Existing legacy AND tenant credentials/state contents, inode, UID/GID, mode, size, mtime and ctime were preserved. **Atime exception:** the first cutover passed runtime acceptance but its strict guard reverted only image/Compose after normal startup advanced access times on two existing files (encrypted tenant credentials and tenant registry). After exact diagnosis the owner authorized a second cutover with that narrowly limited read-atime exception; nothing, including atimes, was restored. Successful retry used a fresh baseline and had no further protected content/metadata differences. Do not claim all metadata identical across both attempts.

Private HTTPS health/UI/CSS/JS200 and exact assets/manual form, OIDC metadata, unauthenticated new probe401 plus existingAPI401, issuer302/PKCE/state/nonce/secureLaxcookie passed. Public8443=404, oneapp/no relay/noports/compose-only/private route remain. No actual user login/token exchange/registration/provider request/write occurred during rollout. Issuer auth.broe.me/client kindlesyncer and legacy owner unset remain unchanged.

Private evidence: maintenance/kindlesyncer/native-probe-build.qLWwSXnL, successful retry under rollout-retry-one. Immediate image-only rollback tag kindlesyncer:rollback-pre-native-qlwwsxnl retains ddc7ee20…. Verify live identity/concurrency before recovery; never restore vault/registry/database/keys/mappings/atimes or shared provider config. Root/remote operations docs record the atime-only exception explicitly.

## Historical callback compatibility fix (prior image)

The reviewed scope-parameter fix is deployed as `kindlesyncer:oidc-scope-validation-4nktf7yy`, image `sha256:ddc7ee20154eb38533f4fa6822f04af08f29b3257bd1d51aee520f4cee73ea28` (12,229,800 bytes, Go1.27.4). Its31-input manifest was `d6400c990c907ea8aebc16925a4351ecb5839fb7a86b19c871e08de324fd3e9f`; only production delta is internal/connect/oidc.go, hash b1408674de11f7215128a497d40eb7480c81b73eb50a978c74f83087a12c220b. The initial activation record below describes the prior image, not the active container.

The human's original callback included singleton code/iss/scope/state and was rejected before token exchange. Callback scope is now allowed only as ignored ancillary metadata; duplicate/bounds/state/cookie/issuer/PKCE/token/session checks remain. Realistic TLS/mock-browser regressions and focused source review passed. Fresh static/scratch/network-none smoke and app-only deployment acceptance passed: healthy restart0, trusted private UI/assets, metadata/API401/login redirect/secureflowcookie/PKCE, public404, oneapp/noports/compose-only. All protected contents/metadata stayed equal except Compose image; Authelia, auth settings, secrets and all state were unchanged. No IdP restart, actual callback replay, token exchange or provider operation.

Open a **fresh https://kindlesyncer.broe.me/** and choose **Sign in with SSO**; do not reload the failed callback URL. Human live token/claims/tenant verification remains. Legacy owner is still unset. Private evidence: maintenance/kindlesyncer/oidc-scope-build.4nKtF7yy; scoped image rollback tag kindlesyncer:rollback-pre-scope-4nktf7yy retains prior474ec56. Never restore state or shared configuration for this image-only change.

## Initial OIDC activation record (prior image)

User-authorized activation on2026-11-30 deployed the accepted Go1.27.4 scratch image `sha256:474ec56d8d84884ca2ecc4b1173079291ec5f693a5c9f331a096750dddfc5809` (12,229,800 bytes), tag kindlesyncer:oidc-validation-zkpkb7sy, manifest `0c962bd01f6409ec8582063f8acb163fd35094466896e51868f6bf4a83112099`. All31 local production inputs matched. Container after restart acceptance: `20f5e081a77e8336a3f9a6375ad82c60bec72d2d1ac23045be4f623a2152821f`.

Authentication is now **OIDC**, issuer **https://auth.broe.me**, client ID **kindlesyncer**, callback **https://kindlesyncer.broe.me/auth/oidc/callback**. Existing Authelia v4.39.28 provider was reused; only the confidential client was added, with code/S256/openid/client_secret_basic and built-in two_factor policy. MFA is required; that policy is not a group allowlist. Unrelated clients/keys/policies were preserved, and installed-version config validation plus trusted discovery/login readiness passed.

The existing external admin.env now holds OIDC settings; its original admin secret is preserved but disabled as an access path in OIDC mode. New secret file `/mnt/apps/v2/state/kindlesyncer/secrets/oidc-client-secret` is0600 UID/GID10001 and bound read-only to /run/secrets/oidc-client-secret. The provider stores its official PBKDF2-SHA512 digest; neither value belongs in chat/source/logs. Compose root still contains exactly compose.yaml. New users use data/observer.sqlite3.users; the **legacy owner is unset**, so original DB/vault/key/config stay unassigned, unopened and content/metadata-preserved. No vault rewrite or automatic owner claim.

Initial and restarted acceptance passed: private HTTPS health/UI/assets, source-matched assets, OIDC metadata, unauthenticated API401/legacy login401, secure five-minute Lax flow cookie, login302 with state/nonce/S256 to the verified issuer, and IdP303 to its own login. Actual Chromium verified TLS/SSO button/hidden token form. One app/no relay/no ports/public8443=404 remain. No user login/token exchange, principal provisioning, Amazon/kosync request or native registration occurred. **Next human step:** sign in with existing Authelia account+MFA; first workspace is empty until explicit verified-subject legacy-owner assignment. See AUTHENTICATION.md; never share session data or subjects in chat.

Private transaction evidence/backups: `/mnt/apps/v2/maintenance/kindlesyncer/oidc-activation.4tthf91c/`. Immediately prior actual image was `sha256:87b3f2f11ab9914f277c602481c456e9aa03b6220626642f32f3b4841c148517`, retained as kindlesyncer:rollback-pre-oidc-4tthf91c. Recovery is scoped image+OIDC settings/secret mount and, if needed, only the exact new client fragment in current Authelia config after validating no concurrent edits. Never restore shared config wholesale or DB/vault/master key/user state. Do not rerun the one-shot activation script as a startup/rollback command. An initial readiness-template failure was rolled back before touching the app; corrected trusted-HTTPS readiness completed successfully.

The historical verification/deployment records below do not override this active image/authentication state.

## Access and current topology

Open **https://kindlesyncer.broe.me** on the local network. Local DNS **10.0.0.200** resolves it to **10.0.0.2**; no AAAA record is used. The existing trusted certificate covers `*.broe.me`. Use **Sign in with SSO** through auth.broe.me. The original admin token remains private in admin.env for deliberate recovery only; it is not accepted in OIDC mode.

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

## Historical isolated OIDC image verification (before activation)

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
