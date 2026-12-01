# HTTPS 邮件服务适配（Resend）

Okwhip modification, 2026-12-01. Goal: deliver console mail over one HTTPS email API instead of SMTP, so the SMTP egress can stay closed. **Default off. This PR does not enable real sending.**

## What changes when the owner switches it on
- `设置 → HTTPS 邮件服务` (admin, password re-auth): Resend API key (encrypted with the local master key, `conf/supplier/.okwhip-mail-provider.json`, 0600, write-only) and up to 10 allowed sender domains.
- While enabled, every `mail_service.EmailSender` send (campaigns, API mail, notifications) goes through the provider; **SMTP is never dialled and there is no SMTP fallback**. An unreadable settings file also fails closed.
- The From address must remain the local mailbox the sender was built for (a `From` header to another address is refused) and its domain must be in the allowed list.

## Gates (all must be true for a real send)
1. `BILLIONMAIL_MAIL_DELIVERY_ENABLED=true` (deployment; currently false) — checked first and again immediately before the request.
2. Provider enabled with key + domains.
3. HTTPS broker enabled (`BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED`) with purpose `mail`; there is no direct-connection fallback.
Missing 2 or 3 returns the outbound-policy *disabled* error, so queues keep the message pending instead of marking it failed.

## Request and outcomes
- Exactly `POST https://api.resend.com/emails`, JSON fields `from,to(≤50),subject,html|text,reply_to,headers` only; pass-through headers limited to `List-Unsubscribe`, `List-Unsubscribe-Post`, `List-Id`, `X-*`. No attachments/cc/bcc/scheduling/templates.
- `Idempotency-Key` = `bm-` + sha256(Message-ID + recipients)[:48]; the provider dedupes for 24h.
- One attempt, no automatic retry. 2xx with id → sent. 4xx (except 408/409) → rejected, not sent. 5xx, 408, 409, transport error, 2xx without id → **uncertain** (may have been sent; do not resend immediately).

## Broker rule (`deploy/local-ai/broker/mail_operations.py`)
Purpose `mail` only: host `api.resend.com`, path `/emails`, no query, `Authorization: Bearer re_…`, required `Idempotency-Key`, JSON ≤ 1 MiB without duplicate keys, closed field set above. `Idempotency-Key` is refused for every other purpose.

## Not covered (next stage)
- Bounce/complaint/delivery webhooks (Resend uses Svix signatures) → suppression and stats.
- Postfix-side features on this path: BCC archive rules, local DKIM (the provider signs with its verified-domain DKIM), maillog-based stats.
- Relay/SMTP connection test endpoints still use SMTP; they stay blocked by the delivery gate and kernel egress.
- Batch endpoint, attachments, other providers (SES/Postmark).

## For Root before any enablement
- Broker egress to `api.resend.com:443` for purpose `mail` only.
- Owner creates a Resend key with *Sending access* restricted to the verified domain and enters it in the UI. No MX / Email Routing / existing Resend domain record changes are needed or made.
