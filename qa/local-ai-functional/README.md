# Local functional AI acceptance

This is a QA harness for the real Go application, PostgreSQL and production typed HTTP broker. Upstream providers are **synthetic protocol fixtures**, including native Anthropic Messages and SSE. Passing this harness does not establish that any real account, model entitlement, search subscription or billing arrangement works.

The driver creates a fresh owner-only state, immutable cached images, a nonce Compose project, a distinct internal dual-stack subnet and private named volumes. It freezes a local Unix Docker endpoint using the production `local_engine` helper and rejects overlapping existing networks. It validates the production render before deriving the test composition. No image pull, public provider call, server operation or email delivery occurs.

The test differences are recorded in `result.json`: port 4362, dedicated names/subnets/state, removed broker egress, read-only QA mounts and QA-only process bootstrap. The bootstrap imports the production broker modules unchanged, replaces DNS/pinned HTTPS dialing with a trusted local synthetic TLS endpoint, and changes the UI proxy target only in its own process to the declared QA subnet. TLS chain and original hostname/SNI checks remain enabled. The synthetic Brave data alone is configured as storage-entitled; this does not grant or assert rights for real provider data.

API checks run by `docker exec` in the dedicated core, with local certificate chain/SAN validation and leaf pinning. Port 4362 is reserved for the QA project; this API harness does not claim browser acceptance through that port. The final user profile uses the normal production broker, port 4361 and clean state, owned by the parent integration task.

Run from this checkout after the parent supplies the verified new core reference:

```sh
env PYTHONPYCACHEPREFIX=/private/tmp/billionmail-local-ai-qa-pycache \
  python3 qa/local-ai-functional/run.py \
  --image billionmail-core@sha256:VERIFIED_NEW_IMAGE \
  --output /Users/lijiaming/Projects/N2O-气体/artifacts/local-functional-ai-validation/functional/FRESH_RUN
```

`initial.json`, `entitled.json` and `restart.json` contain bounded results and synthetic identifiers. Initial search entitlement is false: a legacy browser checkbox cannot change it, ephemeral preview works, persistent discovery is refused, and SQL readback confirms zero discovery rows. The operator then explicitly enables entitlement for the synthetic-only data in the dedicated QA environment and recreates core to exercise discovery persistence. Other checks cover four providers' saved/retained/redacted keys, authenticated models, bounded generation and sanitized failures, native Claude SSE into the original AI template save/reload path, keyword/country/type filtering of three synthetic companies, and nine prohibited mail/service entrances. No direct database seed bypasses controllers. Provider counters reject unexpected automatic model requests or retries. Dedicated containers, networks and volumes are removed in `finally` and checked by owner label.

An optional `--browser-window 600` leaves the dedicated fixture running for bounded manual browser observation after API checks pass. `browser-ready-private.json` contains a clearly synthetic QA account only. Creating its listed `browser-complete` file ends the window and triggers resource cleanup; expiry also triggers cleanup. Browser acceptance is recorded separately by the observing agent.

The `*-private.json`, `private-state/` and `private-certificates/` files contain only newly generated **QA** credentials and TLS material. They stay private and must not be published; share the bounded receipts instead. No user key path or SSH directory is accessed.
