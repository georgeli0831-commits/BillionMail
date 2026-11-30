# Local console smoke

Runs the exact `deploy/console/compose.yaml` through its strict launcher validation. Requires four already-present, separately verified `linux/amd64` images. It never builds, pulls, publishes ports, deploys to a server, or starts a mail service. The Docker endpoint must be a single verified local Unix socket; simultaneous host/context variables are refused.

Use a **new**, private absolute output directory. The fixed `okwhip-console` project must have no existing resources. Every rendered volume/network name and service container name must be absent regardless of labels, so an unlabelled or foreign resource cannot be reused or removed. Run with a local Docker engine authorized to create this isolated fixture:

```sh
python3 qa/console-smoke/smoke.py \
  --core-image 'your-core-repository@sha256:VERIFIED_DIGEST' \
  --guard-image 'your-guard-repository@sha256:VERIFIED_DIGEST' \
  --pg-image 'postgres@sha256:VERIFIED_DIGEST' \
  --redis-image 'redis@sha256:VERIFIED_DIGEST' \
  --output '/absolute/new/private/console-smoke-output'
```

The driver generates distinct synthetic credentials into a mode-0600 fixture env. No credential is a CLI argument. A fixed shell command inside PostgreSQL uses its existing password environment without interpolating user-provided shell text. The private env is deleted during fixture cleanup. Full Compose renderings, container environments, tokens, PEM certificates and private keys are never exported as receipts.

The output directory contains filtered structural evidence, stage labels, sanitized logs and SHA-256 hashes of the profile and verification code. Never publish a private env or an unreviewed artifact directory. Existing fixtures and other Docker projects are not removed.

## Checks

- Four real services become healthy with no restarts: guard, core, PostgreSQL and Redis. PostgreSQL has `network_mode: none` and shares only its Unix socket. Core shares guard's network namespace and hosts file, has no Docker socket, drops all capabilities except `NET_BIND_SERVICE`, and has a read-only root filesystem.
- Core's actual fixed loopback HTTP health must pass. Interactive checks use loopback HTTPS so the original Secure cookie is preserved. Every new TLS connection validates the loopback SAN against the locally generated leaf certificate, then checks its exact DER pin **before** sending headers, credentials or cookies. No global verification bypass exists.
- The original index bytes match the packaged file. Six referenced original static assets return successfully. A real synthetic administrator can log in; only the token-present boolean is exported.
- The fresh database contains the expected unique relay-domain index. The database is created in fresh named volumes and is removed afterward.
- Roundcube, Rspamd, queue flush and flush-by-ID, relay test, test send, task resume, blacklist-alert configuration and manual DNS-blacklist check return their explicit unavailable response. The JSON APIs retain the upstream HTTP200/application-code503 convention; the two UI service paths return HTTP503. No outbound denial counter increments during those blocked requests.
- The real core image's readiness wrapper refuses missing markers, a different network namespace, and delivery=true with the expected reasons. No application starts in those negative fixtures.
- Stopping guard leaves the already-running core in the same restricted kernel namespace: its inode stays equal and four disallowed IPv4/IPv6 targets remain denied. Read-only counter helpers use the verified guard image, share the captured own core ID, drop all capabilities except NET_ADMIN and only execute `guard.py counters`; If the endpoint retains routes, IPv4 and IPv6 drops must each increase at least two. If Docker removes the endpoint, core must have only loopback and no non-loopback routes, with all four failures specifically ENETUNREACH/EHOSTUNREACH; these are reported as pre-nft routing failures, never claimed as DROP hits. A read-only helper also compares actual nft semantics to the original snapshot after stop. They never install rules or access host namespaces. Docker refuses a new container joining the stopped guard, without falling back to another network.
- No core error lines, credentials or JWT-like token values appear in captured logs. Only task-owned containers, network and fresh named volumes are removed. Negative helpers use fresh nonce names plus a run label, capture the created full CID and verify ID/name/label before ID-only removal. Outer cleanup recovers a timed-out create by its unique run label, verifies ownership again and reports any leftovers. A name collision never triggers removal by name.

## Scope

The network counter/positive-control matrix is separately covered by `core/qa/b2-network/`. This smoke does not start Postfix, Dovecot, Rspamd or Roundcube, does not inject mail into a queue, and is not full mail-stack, production host-firewall, provider or deployment acceptance. FORWARD policy is covered by the separate namespace check, without a routed positive-control receiver. AI/search external HTTPS remains denied; no unrestricted exception is introduced.

Cleanup runs for failures after validated setup. A sudden process or Docker-engine kill may require manual removal of this fixture's resources; inspect ownership first. Local image/cache objects are retained.

Run the ten pure mocked ownership/timeout and all-name collision regressions with `python3 qa/console-smoke/test_fixtures.py`; they do not call Docker.
