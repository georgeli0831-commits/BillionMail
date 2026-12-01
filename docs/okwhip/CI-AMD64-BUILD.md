# GitHub amd64 core build (task draft)

Goal: every reviewed merge to `okwhip/main` produces the core amd64 image in GitHub, so nobody builds by hand. The server and its release path stay as they are.

## Boundaries
- Build only. No secrets in the workflow, `contents: read`, no registry push, no deploy, no SSH or CA key in CI.
- The server does not pull from a registry. The existing local release executor (closed egress, local keys) stays the only thing that applies a release.
- The original `Dockerfiles/core/Dockerfile` is used unchanged.
- The frontend is always rebuilt (normal build plus `build-for-git.js`) with the non-secret `BILLIONMAIL_ADMIN_RETURN_URL=https://okwhipwholesale.com/admin/overview`; a stale `core/public/dist` can no longer ship.
- The binary is static (`CGO_ENABLED=0`): the image is Alpine, and core has no cgo dependency.

## Workflow
`.github/workflows/okwhip-core-amd64.yml` runs on pushes to `okwhip/main`, on PRs to it (same build, as a check) and on demand.

- The image carries the three labels `deploy/production/validate.py` requires: `org.opencontainers.image.revision=<source SHA>`, `org.okwhip.local-ai.profile=local-ai-v1`, `org.okwhip.core.trusted-proxy=v1` (set with `--label`; the Dockerfile is unchanged).
- Output is an OCI archive whose `index.json` holds exactly one linux/amd64 manifest (no provenance/SBOM manifests). The workflow checks the manifest blob hash, the config's os/arch and labels.
- Load acceptance in CI: the artifact is copied with `skopeo copy --preserve-digests` into a throwaway local registry, pulled by `repo@<manifest digest>`, and `docker image inspect` must show that exact reference in `RepoDigests`, linux/amd64 and the three labels; the binary and `public/dist/index.html` must exist in the image.

The artifact `okwhip-core-amd64-<sha>` (kept 14 days) holds `okwhip-core-amd64.oci.tar` and its `.sha256`, `billionmail-amd64.sha256`, `frontend-dist.sha256` and `build-receipt.json` (source SHA, run id, platform, manifest digest, config digest, admin return URL).

## Release executor change (Root, local)
1. Download the artifact for the frozen main SHA only; `sha256sum -c` the archive; the receipt must name the frozen SHA.
2. Copy it with digests preserved into the executor's own store/registry and reference it as `repo@<manifest digest>` from the receipt, so `CORE_IMAGE` stays an immutable `repo@sha256` (state.py) and RepoDigests match (transport).
3. Existing verification and apply steps unchanged. Any mismatch stops the release.

## Open decision before the first CI release
Today's production core is `Dockerfiles/local-ai-core` layered on a locally verified immutable base (`LOCAL_BASE`), and the local build script checks the RootFS layer prefix against that base. The CI image is built from `Dockerfiles/core` directly (same pinned Alpine digest and APK versions, but its layers are new bytes), so it will not share that base prefix. Either the executor accepts a CI-built base (and the prefix check moves to the CI receipt), or CI is given the verified base as an input. This is not decided in this PR; until then the CI artifact is not a drop-in release.

## Acceptance
- The draft PR's own run is green, including the registry load acceptance, and its artifact downloads.
- Root independently loads the artifact on the executor and gets the same manifest digest, labels and RepoDigests.
- One release from a CI artifact passes the existing post-apply checks; until then the local build stays the fallback.

## Not in this task
- Pages non-secret settings in the repo (n2o-site `wrangler.toml` `[vars]`, such as `ADMIN_USER`). Once a Pages project has a `wrangler.toml`, that file becomes the source of truth for all its bindings, so it must list every existing D1/KV/vars binding first. Do it as a separate PR after the current bindings are read with Pages permission.
- Pinning third-party actions by commit SHA (follow-up hardening).
