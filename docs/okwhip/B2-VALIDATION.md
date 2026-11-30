# B2 isolated console review

Local-only acceptance. No host change, production deployment, image publication, provider credentials or delivered mail. The original Chinese UI, sidebar, original mail editors and full mail-stack composition remain; the additional console profile disables delivery rather than deleting modules.

## Source identity

The final combined image input is public commit `f4d848b9974c66c29b1eacd3d1860a4e7a5075da` on `codex/prelaunch-safety`. This combines B1, B2 and the packaging PR. The B2 review branch has the same `core` tree `747033aa2fd3fc6d3a0822489a5f7718f277cece`; use packaging PR21 for the matching core Dockerfile tree `3fbfe945643f5598551eda46d2c6cf179c9ac916`. Guard Dockerfile tree is `9b1a02cd5fe9e80ab759d738201afd60c64f6fa1`. Later QA/docs-only commits do not change these runtime trees.

The exact local amd64 image is `billionmail-core@sha256:a559eb3a75599f90b666962b8acbbc75e886acbea6d4a3e7ed3617ade72bf6a8`; matching extracted ELF SHA256 `a1ef63cfd8daf06efecfe2534d5f31d82d98adeae0c0d9e0cdade73f61706d36`. Images remain local and have not been pushed to a registry.

## Implemented behavior

- Default mail refusal precedes credentials, existing connections, AUTH callbacks, envelopes/retry and application acceptance. Pending work is retained; a completed or uncertain DATA handoff never becomes unattempted/pending. Docker factory ignores daemon environment while blocked and returns unavailable locally.
- The standalone profile runs only core/guard/PG/Redis, with no host ports, mail daemons, old queue or Docker socket. PG uses its original Unix socket and no IP network. Core lacks NET_ADMIN/NET_RAW. Verified guard readiness precedes execution; it permits only exact Redis flows, HTTP replies and narrow local/network-control traffic.
- Fresh TLS identity is generated offline; public-IP and manual blacklist scans report unavailable. Core executes the Go binary directly. Original unsafe scalar-index lookup and inverted backup-existence condition are corrected; PG tests prove correct uniqueness, repeated initialization, deduplication, unrelated-index handling and preserved legacy backup rows.

## Evidence

| Check | Evidence |
| --- | --- |
| Full Go build/vet/test + isolated PG/SDK | [738 passing tests/44 packages](validation/prelaunch-go-20261130.json); 17 special UI/capture fixtures explicitly skipped. |
| Original frontend | [184 passing tests, normal build, 98 styles/95 icons](validation/prelaunch-frontend-20261130.json). Static/API checks are not browser visual approval. |
| Exact amd64 binary and all 280 assets | [Image identity](validation/prelaunch-image-20261130.json). |
| Packages/runtime imports/whole-image indicators | [Separate packaging receipt](validation/prelaunch-runtime-packages-20261130.json): 35 runtime imports,96 runtime files, tests removed; no complete private keys. |
| Kernel boundary + current launcher | [14 dual-stack positive/negative cases](validation/b2-network-20261130.json), existing flows, gateway-specific counters, Redis/HTTP positives, marker/rule tamper,9 launcher groups. |
| Actual fresh console | [Final actual console receipt](validation/b2-console-20261130.json):4 healthy services/restart0, HTTPS trust/SAN/pin before each request, real login, original index/6 served assets,9 unavailable routes, correct fresh unique index, no ERROR/credentials/JWT in logs, zero blocked-API egress attempts. Guard stop keeps the inode but Docker removes eth0/routes: four ENETUNREACH results and unchanged nft semantic snapshot prove no fallback; this is not claimed as post-stop DROP hits. New namespace join fails,3 invalid wrappers refuse, and all own resources/private env are removed. |

[Reproduce the actual console fixture](../../qa/console-smoke/README.md); its non-production credentials are generated into a mode0600 private file and deleted. Negative containers use unique ownership labels and created IDs; preexisting resources are not deleted. Ten mock tests cover preexisting foreign/unlabelled volumes/networks, container collision, mismatched ownership and timeout cleanup.

See [console operation and limits](CONSOLE-RUNBOOK.md). No running Postfix queue/transport deferral, production host firewall, cloudflared/Access, live AI/search/WhatsApp provider or actual mail delivery is claimed. [B1](B1-VALIDATION.md) remains blocked by the two missing-AUTH runtime cases. Preserve that gate when reviewing or merging code.


## Changes reported to the owner

Optimized existing SMTP TLS/authentication/form payloads, offline first startup/public-IP handling and relay database initialization/backup protection. Added an isolated no-delivery console startup profile and reproducible guard/application/lifecycle acceptance tooling. No sidebar/business module is removed or redesigned in this safety phase; no live AI/search/WhatsApp integration or new business feature is claimed here.
