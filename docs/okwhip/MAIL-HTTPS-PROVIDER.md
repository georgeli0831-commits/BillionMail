# HTTPS 邮件服务适配（Resend）

Okwhip modification, 2026-12-01. Goal: deliver console mail over one HTTPS email API instead of SMTP, so the SMTP egress can stay closed. **Default off. This PR does not enable real sending.**

## What changes when the owner switches it on
- `设置 → HTTPS 邮件服务` (admin, password re-auth): Resend API key (encrypted with the local master key, `conf/supplier/.okwhip-mail-provider.json`, 0600, write-only) and up to 10 allowed sender domains.
- While enabled, every `mail_service.EmailSender` send (campaigns, API mail, notifications) goes through the provider; **SMTP is never dialled and there is no SMTP fallback**. An unreadable settings file also fails closed.
- The From address must remain the local mailbox the sender was built for (a `From` header to another address is refused) and its domain must be in the allowed list.

## Gates (all must be true for a real send)
1. Deployment allows HTTPS mail: `BILLIONMAIL_MAIL_HTTPS_PERMITTED=true` (production profile fixes it to true) **or** the legacy `BILLIONMAIL_MAIL_DELIVERY_ENABLED=true` — checked first and again immediately before the request.
2. Owner switch: provider enabled in the console with key + domains (default off).
3. HTTPS broker enabled (`BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED`) with purpose `mail`; there is no direct-connection fallback.
Missing any gate returns the outbound-policy *disabled* error, so queues keep the message pending instead of marking it failed.

## SMTP stays hard off (separate switches)
`BILLIONMAIL_MAIL_DELIVERY_ENABLED` stays fixed `false` in state, `core_entry` and compose, and governs everything SMTP: Postfix/Dovecot/Rspamd, SMTP connect/AUTH/DATA, relay and SMTP tests, blacklist/quota alert mail, Roundcube, legacy mail timers. The guards keep 25/465/587/2525 egress closed. `BILLIONMAIL_MAIL_HTTPS_PERMITTED` is only a ceiling:
- `outboundpolicy.Require/Enabled` = SMTP only (unchanged).
- `outboundpolicy.MessagesEnabled/RequireMessages` = SMTP flag **or** (ceiling **and** owner switch). Used by message-level work: creating/resuming campaigns, API mail, subscription/unsubscribe confirmations, the campaign and API queue workers, `NewEmailSenderWithLocal`.
- `outboundpolicy.RequireHTTPS` = SMTP flag **or** ceiling; used inside the provider request.
- With SMTP off and the ceiling on, `timers.Start` arms only the campaign executor, its idle cleanup and the API mail queue; each tick re-checks the owner switch. No Postfix/Docker/relay/DNS job starts.
- In HTTPS mode `NewEmailSenderWithLocal` does not read SMTP mailbox credentials.
So the owner can later turn sending on alone: save key and domains in the console, switch on. Turning the switch off stops new dispatch immediately and keeps queued work pending.

## Request and outcomes
- Exactly `POST https://api.resend.com/emails`, JSON fields `from,to(≤50),subject,html|text,reply_to,headers` only; pass-through headers limited to `List-Unsubscribe`, `List-Unsubscribe-Post`, `List-Id`, `X-*`. No attachments/cc/bcc/scheduling/templates.
- `Idempotency-Key` = `bm-` + sha256(Message-ID + recipients)[:48]; the provider dedupes for 24h.
- Campaign crash recovery (`resetFetchedRecords`): each campaign recipient has a dispatch key `campaign:<task>:<recipient>` and a row in `okwhip_mail_https_dispatch`. The Message-ID is reserved there before tracking links are built; before the single HTTP call the exact JSON body, its SHA-256 and the idempotency key (`dk-` + sha256(key, attempt)) are committed as `sending`. Recovery of the same dispatch reuses the reserved Message-ID and replays the stored bytes with the same key (Resend dedupes for 24h); a recorded `accepted` sends nothing. An unresolved attempt older than 23h is **not** re-sent (`ErrNeedsReview`, manual check). A definite 4xx rejection allows a fresh attempt with a new key. A message built with a different Message-ID than the reserved one is refused before I/O.
  - Replay is allowed only when the frozen From and recipients equal the current ones and the frozen sender domain is still allowed now; otherwise `ErrIdentityDrift` (no I/O, the uncertain attempt and its key stay unchanged, no new key).
  - Outcomes are recorded only for the exact attempt + key. `accepted` is terminal and may promote `unknown` (a concurrent same-key request was accepted); `unknown`/`rejected` only replace `sending`; results of an older attempt change nothing. A replay blocked locally before I/O (delivery gate, request build) changes nothing. API mail keeps its fixed Message-ID key (unchanged).
- One attempt, no automatic retry. 2xx with id → sent. 4xx (except 408/409) → rejected, not sent. 5xx, 408, 409, transport error, 2xx without id → **uncertain** (may have been sent; do not resend immediately).

## Broker rule (`deploy/local-ai/broker/mail_operations.py`)
Purpose `mail` only: host `api.resend.com`, path `/emails`, no query, `Authorization: Bearer re_…`, required `Idempotency-Key`, JSON ≤ 1 MiB without duplicate keys, closed field set above. `Idempotency-Key` is refused for every other purpose.

## Not covered (next stage)
- Bounce/complaint/delivery webhooks (Resend uses Svix signatures) → suppression and stats.
- Postfix-side features on this path: BCC archive rules, local DKIM (the provider signs with its verified-domain DKIM), maillog-based stats.
- Relay/SMTP connection test endpoints still use SMTP; they stay blocked by the delivery gate and kernel egress.
- Campaign success/failure counters that read Postfix maillog do not update on this path; the dispatch ledger holds each outcome.
- Batch endpoint, attachments, other providers (SES/Postmark).

## For Root before any enablement
- Broker egress to `api.resend.com:443` for purpose `mail` only.
- Owner creates a Resend key with *Sending access* restricted to the verified domain and enters it in the UI. No MX / Email Routing / existing Resend domain record changes are needed or made.

## Settings array binding regression

GoFrame 2.9 measures `max-length` on a slice's serialized string, so that rule incorrectly refused a single ordinary sender domain. The request now checks array shape, and the controller explicitly rejects more than 10 submitted items before password or private-storage work. Domain normalization and the service's 10-domain limit remain, as do administrator, same-origin JSON, password re-authentication, encryption and delivery gates. Real local HTTP tests cover 1/10 accepted bindings, 11-item refusals (including duplicates), non-array input and required passwords; no refused or unauthorized request reaches the provider save function. Synthetic service tests retain domain-format and encrypted-storage coverage. No test configures a real provider or sends mail.
