# GitHub amd64 core build (task draft)

Goal: every reviewed merge to `okwhip/main` produces the core amd64 image in GitHub, so nobody builds by hand. The server and its release path stay as they are.

## Boundaries
- Build only. No secrets in the workflow, `contents: read`, no registry push, no deploy, no SSH or CA key in CI.
- The server does not pull from a registry. The existing local release executor (closed egress, local keys) stays the only thing that applies a release.
- The original `Dockerfiles/core/Dockerfile` is used unchanged.
- The frontend is always rebuilt (normal build plus `build-for-git.js`) with the non-secret `BILLIONMAIL_ADMIN_RETURN_URL=https://okwhipwholesale.com/admin/overview`; a stale `core/public/dist` can no longer ship.
- The binary is static (`CGO_ENABLED=0`): the image is Alpine, and core has no cgo dependency.

## Workflow
`.github/workflows/okwhip-core-amd64.yml` runs on pushes to `okwhip/main`, on PRs to it (same build, as a check) and on demand. The artifact `okwhip-core-amd64-<sha>` (kept 14 days) holds:
- `okwhip-core-amd64.tar` (docker image archive) and its `.sha256`;
- `billionmail-amd64.sha256`, `frontend-dist.sha256` (per-file);
- `build-receipt.json` (source SHA, run id, tag, admin return URL).

## Release executor change (Root, local)
1. `gh run download --name okwhip-core-amd64-<frozen sha>` for the frozen main SHA only.
2. Verify `sha256sum -c okwhip-core-amd64.tar.sha256` and that `build-receipt.json` names the frozen SHA.
3. `docker load`, then the existing verification and apply steps unchanged. Any mismatch stops the release.

## Acceptance
- The draft PR's own run is green and its artifact downloads.
- The loaded image has the expected x86-64 binary, `/opt/billionmail/core/public/dist` matching `frontend-dist.sha256`, and the admin return link in the built frontend.
- One release from a CI artifact passes the existing post-apply checks; until then the local build stays the fallback.

## Not in this task
- Pages non-secret settings in the repo (n2o-site `wrangler.toml` `[vars]`, such as `ADMIN_USER`). Once a Pages project has a `wrangler.toml`, that file becomes the source of truth for all its bindings, so it must list every existing D1/KV/vars binding first. Do it as a separate PR after the current bindings are read with Pages permission.
- Pinning third-party actions by commit SHA (follow-up hardening).
