# Persistent real local AI profile

This profile is separate from `deploy/console`. It runs the real core with its real PostgreSQL/Redis and private persistent configuration. Mail delivery remains false; no mail-service container, spool or Docker socket exists. External AI/search operations require operator configuration and explicit application actions, through the separate typed broker. It is not a synthetic UI and is not server deployment.

Five services: broker alone publishes the fixed UI reverse proxy at 127.0.0.1:4361 to core80; core shares the new guard namespace; PostgreSQL has no IP network and uses a Unix socket; Redis has only the internal network; broker alone joins internal plus egress networks. Core can initiate TCP only to exact Redis6379 and broker8088, with no DNS, host gateway or direct public HTTPS/SMTP route. The guard owns only its own namespace's NET_ADMIN. Core retains only NET_BIND_SERVICE. The broker contract and destination/schema/secret rules are maintained in its own directory/catalog.

Only `127.0.0.1:4361:80` is published. Existing4350 and4360 processes are untouched. The real Go local-mode middleware must enforce Host/Origin and original authenticated sessions; static health is not login acceptance. Startup waits for guard, DB, Redis, broker and core health. Missing broker or changed marker is not permission for direct egress.

## Initialize and start

Use a canonical absolute **new** state directory outside the repository. All parent directories must already exist. Initialization generates an owner ID, distinct random DB/Redis/admin credentials, a64hex broker token and a32raw-byte master key. Files are0600 and the directory0700; nothing secret is printed. Obtain the real administrator login from the owner-only runtime.env locally, not from logs or a public document.

```sh
python3 deploy/local-ai/launch.py init /absolute/private/local-ai-state repository@sha256:VERIFIED_NEW_CORE
python3 deploy/local-ai/launch.py validate /absolute/private/local-ai-state
python3 deploy/local-ai/launch.py up /absolute/private/local-ai-state
python3 deploy/local-ai/launch.py status /absolute/private/local-ai-state
python3 deploy/local-ai/launch.py stop /absolute/private/local-ai-state
```

The core image must carry `org.okwhip.local-ai.profile=local-ai-v1`, be locally present and immutable, and have passed final-source acceptance. The old pinned core image is only a verified Python runtime for broker/tests, not the functional application. No implicit pull, remote Docker endpoint, ambiguous context/host selection or Compose overlay is accepted. Every command freezes one verified local Unix engine endpoint.

Stop only stops verified owned container IDs. It does not remove containers, networks, volumes, configuration or keys. Up recreates services to avoid a stale shared namespace after guard restart; all named data volumes persist. Only exact matching owner/profile/Compose-role resources may be reused. Existing foreign/unlabelled same-name volumes, networks or containers are refused. Keep state.json, runtime.env and both key files with the persistent volumes; replacing the master key loses access to encrypted provider credentials.

The private conf volume covers supplier, chat, askai and token cache paths. Core starts with umask077 and private directory modes. The supplier-template directory begins empty; provider contents/keys are configured through the real application, never seeded with fixture data. PostgreSQL, core data/logs/templates/SSL and guard state also use labelled named volumes. There is deliberately no data-deletion command.

## Validation

```sh
python3 -m unittest discover -s qa/local-ai-runtime -p 'test_*.py' -v
python3 qa/local-ai-runtime/network_stub.py --output /absolute/new/private/validation-output
```

Structure tests render the actual Compose with synthetic private state and mocked image metadata. The network fixture uses pinned images, a fresh internal dual-stack network, byte-only broker/Redis sinks and the same new guard install code. It proves positive control, exact endpoint allow/deny counters, gateway/DNS denial, HTTP responses, wrapper pre-exec attestation and broker stop/restore isolation. It never starts the real Go core, a provider or a mail daemon. New-source real application login, persistence, model/search/email generation and no-key-leak acceptance remain separate required evidence. Paid/provider calls must not be inferred from fixture success.
