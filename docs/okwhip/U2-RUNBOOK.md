# U2 operations runbook

Use this with [U2.md](U2.md), the approved [U2-PLAN.md](U2-PLAN.md) and
[U1.md](U1.md). These are release procedures, not evidence that a release or
deployment has occurred. No production enablement is performed by this document.

For the v4.9 external SMTP relay capability, original UI entry and deployment
checks, see [the deployment runbook](DEPLOYMENT-RUNBOOK.md). A successful SMTP
connection check does not establish U1/U2 enforcement or actual delivery.

## Before enabling issuance

1. Deploy the version that requires a recipient link in production. Keep
   issuance off while verifying how the public route handles requests lacking
   that proof and use a disposable recipient for valid-link checks.
2. Use the stable, trusted HTTPS console origin for production. Verify that
   GET and POST on `/api/okwhip/unsubscribe` reach the consumer directly
   without console login, safe-path cookies, CAPTCHA or click tracking. A
   valid one-click POST returns without a redirect.
3. Back up the existing database using the normal backup procedure. Confirm the
   U1 policy tables and original contact tables are available. If BM2 is enabled,
   its capture storage must also be available; a capture failure rolls back the
   opt-out rather than silently dropping the event.
4. Configure application and external proxy/CDN logging separately. App redaction
   does not remove token/email queries, Referer or User-Agent from an upstream
   access/error log, trace or retained request dump. Check actual emitted logs
   with synthetic data before release.
5. Complete the build, regression tests and independent release review.
   Verify both unsubscribe headers are covered by a valid DKIM signature in a
   raw message delivered through the actual production provider before opening
   ordinary campaign sending.

These settings illustrate issuance in a local or staging environment.

```dotenv
BILLIONMAIL_OKWHIP_BM4_ENABLED=true
BILLIONMAIL_OKWHIP_U1_ENABLED=true
BILLIONMAIL_OKWHIP_U2_ENABLED=true
BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN=https://unsubscribe.example.invalid
```

Only literal `true` enables these features. Set the real trusted origin before
starting an issuer; credentials, query, fragment and application paths are
rejected. Enabled startup performs idempotent U2 initialization and stops on a
migration error. Do not mark an instance healthy when startup failed.

## Verify acceptance and enforcement separately

Use isolated synthetic recipients and schema fixtures for the following checks;
do not submit a real customer's address as a smoke test.

| Check | Required observation |
| --- | --- |
| GET issued link | Confirmation with no database writes; no-store/no-referrer. |
| Cookie-free RFC POST | 200 without Location/Set-Cookie; policy, audit and exact group commit together. |
| Multipart RFC POST | Same acceptance behavior. |
| Unknown, expired or missing link on production GET | Guidance to use or reply to the original email. |
| POST without a recipient link on production | HTTP 400 and no policy, membership or audit writes. |
| Valid browser confirmation on production | Same exact-recipient opt-out as an explicit one-click request. |
| Manual exact-email form with the deployment profile unset | Consistent generic response and changes limited to exact matching memberships. |
| Missing required storage or BM2 write failure | Retryable 503; no partial policy/group/audit and no private log values. |
| All three flags off, existing tables | Previously issued valid token still records an opt-out. |
| Sender U1 check | A new covered send to the suppressed synthetic recipient is blocked before SMTP. |

The last two checks are independent. A reachable consumer with sender U1 off
does not provide global enforcement. An enforcing sender with a broken consumer
does not provide working public acceptance. Keep U1 and its BM4 prerequisite on
in every covered sender process even when new U2 issuance is disabled.

For local PG tests, use the shared fixture lease wrapper and `go test -p 1` as
specified in U2-PLAN. Tests own their disposable schemas; do not remove the shared
container or run package-parallel PG fixture commands.

## Investigate a public failure

- **503 / Retry-After:** inspect safe timestamp/reason and request metadata. Check
  database reachability and required token, policy, public-audit, contact and
  enabled BM2 storage. Restore storage through the normal migration/repair
  process; the public handler deliberately performs no DDL. Retest using
  synthetic data. Keep the response's retry/original-email/reply guidance.
- **Legacy compatibility:** only a definitely absent token table allows a
  verified legacy JWT with its original group validation to use group-only
  acceptance. A database outage or missing policy/audit table is not permission
  to degrade an existing global path. Never describe group-only acceptance as a
  recorded global suppression.
- **400 on production when recipient proof is missing:** follow the link in
  the original email or reply to that message so the sender can record the request.
- **429 on the local manual form:** actual remote peer IP is limited to 10 new requests/minute
  and normalized email to 5/day. Arbitrary forwarded-IP headers do not bypass
  this. An already active suppression can be repeated; valid-token requests are
  exempt from the small manual quotas. Do not disable the limits to test a token.
  Behind a reverse proxy/CDN, many people can share that peer IP and therefore
  the same 10/minute allowance. This implementation does not trust forwarded
  headers. Reassess the limit before deploying behind a proxy. Any later real-IP
  support must trust only an explicitly configured hop and be separately tested;
  merely adding an arbitrary forwarded header is not a supported configuration.
- **Queue storage error before SMTP:** restore storage and retry pending work.
  Invalid immutable recipient/group/template/task metadata is terminal and needs
  correction rather than repeated dispatch. If SMTP already received DATA and a
  reconnect policy lookup failed, preserve the original SMTP result; do not
  manually requeue it as an unstarted U2 storage failure.

Handled typed storage faults emit safe operational warnings and 503 access
records; they intentionally need not emit a framework error file. An empty error
file is normal for that path. Check every actual log sink, and do not paste real
bearer links or raw database errors into tickets or logs.

With the deployment profile unset, an already suppressed address succeeds idempotently,
while a new address can receive 429 after repeated quota-exhausting attempts.
An observer making repeated requests may infer suppression state from that
difference. Generic response text alone does not remove this rate-limit side
channel; this documented behavior is retained for reliable repeat opt-outs.

## Disable issuance without breaking issued links

1. Set `BILLIONMAIL_OKWHIP_U2_ENABLED=false` on issuers and restart through the
   normal process. New outgoing mail resumes the original U2-off path.
2. Keep the consumer route, HTTPS origin and existing token/policy/audit/limit
   storage available. Keep original contact and any enabled BM2 storage needed
   by acceptance. Never drop these tables as a rollback step.
3. Keep sender U1/BM4 enabled for global enforcement. Verify acceptance with an
   existing synthetic token after disabling issuance.
4. Keep the application version that requires recipient proof in production.
   Maintain acceptance of any existing links throughout rollback.

Each token is valid for 365 days. Maintain service and storage for at least the
remaining lifetime of every issued token; record the latest expiry before
retiring an origin or acceptance service. A read-only aggregate avoids exposing
recipients or tokens:

```sql
SELECT to_timestamp(MAX(expires_at)) AS latest_issued_token_expiry
FROM okwhip_unsubscribe_tokens;
```

Preserve suppression history and the first public audit
per active suppression generation. Later explicit opt-outs after owner removal
can create a new generation using a still-valid old token.
