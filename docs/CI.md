# CI and GHCR publishing

`.github/workflows/ci.yml` is a workflow definition, not evidence of a GitHub run. This working directory has no Git repository or configured remote; the workflow will only run after the project is placed in a GitHub repository and the files are pushed. No GitHub run, image publication, or deployment has been performed by adding it.

## Checks and event safety

Pull requests, pushes to `main`/`master` and `v*` tags, and manual dispatch run Go tests, race tests and vet using the version in `go.mod`, plus the dependency-free Node.js status test. A separate job builds the Dockerfile for amd64 without pushing and starts it with a read-only root, writable ephemeral `/data` and `/tmp`, dropped capabilities and a dummy CI-only admin token. It waits at most 60 seconds for the image's own Docker health check and removes the container even on failure. No real accounts, provider credentials or host ports are used. This is a startup/health smoke test, not an integration test against providers; it requires the Dockerfile to supply its health check.

The publish job requires both jobs to pass. PRs (including forks) have only read-only checkout permission, do not log in, and cannot publish; there is no `pull_request_target`. Superseded PR and branch-push runs are cancelled. Tag and manual runs do not cancel an in-progress run, but GitHub concurrency can replace an older pending run in the same group. Actions are pinned to full commit SHAs verified against the official repositories' major-version tags at authoring time; maintainers should review and update these pins deliberately.

## Publishing policy

Pushes to the repository's default branch, **provided it is named `main` or `master`**, and pushes of `v*` tags can publish. Manual dispatch publishes only when run on that eligible default branch. Other dispatch refs and pushes to a non-default `main`/`master` still run checks but do not publish. Tag names matching `v*` trigger the workflow; only valid semantic-version tags produce a semver image tag. Tag protection/release authorization is a repository administrator's responsibility.

The image is `ghcr.io/<lowercase-owner>/<lowercase-repository>`, authenticated with `GITHUB_TOKEN` and job-scoped `packages: write`. Published images have a full commit `sha-<sha>` tag; branch builds also have the branch tag and `latest`. Valid semver tag builds have the normalized full version (for example `v1.2.3` produces `1.2.3`). **Version tags never update `latest`**; it tracks eligible default-branch builds only. No major/minor floating semver tags are produced. Tags are mutable: use the published digest for reproducible deployments. OCI source and revision labels, BuildKit provenance and SBOM attestations are requested; registry/client support affects their visibility. Buildx publishes a multi-platform `linux/amd64` and `linux/arm64` manifest; the smoke test exercises only amd64, not arm64. The GitHub Actions cache accelerates builds and is not a release artifact.

In GitHub, ensure Actions is enabled and repository/package settings permit the workflow token to write packages; an existing package may need its access explicitly connected to the repository. New GHCR packages are private by default: deliberately configure package visibility or grant pull access to the intended deployment identity. Private package pulls require suitable GHCR authentication. Repository administrators must configure any branch protection, tag protection and retention policy they require.

## Deployment is separate

The workflow does not SSH to Artemis, configure SSH secrets, change Compose, or deploy automatically. The current deployment uses a locally built `kindlesyncer:local` image. An operator can separately review the published image and attestations, authenticate for GHCR if needed, and configure a deployment-specific Compose override to use `ghcr.io/<owner>/<repo>@sha256:<verified-manifest-digest>` rather than a floating tag. Preserve existing secrets and persistent data and follow the deployment/rollback procedures in [DEPLOYMENT.md](DEPLOYMENT.md); do not assume that changing the image tag updates a running service.
