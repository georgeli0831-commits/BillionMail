# Actual Postfix B1 TLS probes

This fixture runs the cached `billionmail/postfix:1.6` amd64 image by immutable
digest, with its vendor entrypoint overridden. It reads the actual service
definitions produced by the relay unit test; it does not replace their TLS or
SASL policy. Each case starts a fresh local Postfix queue and a synthetic sink.

The dedicated Docker network is `--internal`, with no published ports or host
network/socket. Containers do not receive `NET_ADMIN`, `NET_RAW` or privileged
mode. `.invalid` peer names resolve through fixture-only `/etc/hosts` entries
and `smtp_host_lookup=native`. The sink generates ephemeral keys in memory,
writes only its public test CA and counters, and always rejects `MAIL` with 451.
It never accepts recipients or SMTP DATA. Each container and its queue are
removed by an ownership label; existing resources are not removed.

From `core/`, first generate the synthetic policy using the focused source test:

```sh
B1_ARTIFACT_DIR=/absolute/project/artifacts/b1-validation/generated \
  GOPROXY=off go test -count=1 -run '^TestRelayTLS' ./internal/service/relay
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOPROXY=off \
  go build -trimpath -buildvcs=false \
  -o /absolute/project/artifacts/b1-postfix-validation/sink-linux-amd64 \
  qa/b1-postfix/sink.go
python3 qa/b1-postfix/run.py
```

Use an approved writable `GOCACHE` if needed. The cached image must include
`linux/amd64`; the harness uses `--pull=never`. No mail credentials are required.
`--source-json`, `--out` and comma-separated `--cases` allow explicit receipts.
The default output is a unique directory under the parent project's artifacts.
The runner checks actual `postconf -P` values against every generated override.
Receipts include image identity, Postfix version, source JSON hash, service and
observed-config hashes, sanitized logs, SMTP counters and container isolation.

The command intentionally returns **exit 1** whenever a safety expectation
fails. Do not turn observed failures into passing tests. In the 2026-11-30
matrix, both LOGIN/587 and PLAIN/465 proceed anonymously to MAIL if the server
does not advertise AUTH. This is an unresolved sending gate, despite successful
TLS identity checks; `smtp_sasl_auth_enable=yes` is not proof of mandatory AUTH.
The matching-cert, rejected-cert/STARTTLS, wrong-password, unsupported-mechanism
and explicit NONE cases are recorded separately. This fixture is not evidence
of production deployment, real-provider compatibility or delivered email.
