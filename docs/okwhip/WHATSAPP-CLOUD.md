# WhatsApp Business Cloud API（官方接口）最小方案

Okwhip modification, 2026-12-01. Scope: text receive + owner-confirmed text reply inside the 24h window. **Not** the whole WhatsApp product.

## Version
- Graph API **v26.0** (released 2026-07-29, per https://developers.facebook.com/docs/graph-api/changelog/versions). Pinned in `whatsappcloud.GraphVersion` and in the broker path regex. Changing it requires both edits and tests.

## Configuration (owner fills in after login; nothing in repo/env)
`设置 → WhatsApp → 官方接口`, password re-auth required on save:
- Phone number ID, WABA ID (digits 5–20).
- App secret (webhook HMAC key) and System User access token (send). Encrypted with the local master key, file `conf/supplier/.okwhip-whatsapp-cloud.json`, 0600, never returned (only `has_*`).
- Verify token is generated server side (48 hex) and shown **once** in the save response; regenerate on demand.
- Changing phone/WABA ID without a new token clears the stored token.
- `enabled` requires phone + WABA + app secret → receive ready. `send_enabled` additionally requires a token → send ready. Defaults are off; production switches are not changed by this PR.

## Webhook `GET|POST /api/okwhip/whatsapp/webhook` (raw route, outside JWT)
- GET: `hub.mode=subscribe` + constant-time verify-token compare → challenge as text/plain; else 404/401.
- POST order: config present → body ≤ 3 MiB → `X-Hub-Signature-256` HMAC-SHA256(app secret, raw body) → only then JSON parse.
- Limits: entries ≤ 100, changes/entry ≤ 100, messages+statuses ≤ 1000 per delivery.
- Accepted only: `object=whatsapp_business_account`, `entry.id == WABA`, `field=messages`, `messaging_product=whatsapp`, `metadata.phone_number_id == phone ID`. Everything else counted as ignored.
- Meta timestamp is the trusted time; timestamps > now+300s are rejected (not stored).
- Dedupe: inbound UNIQUE(waba, phone_id, message_id); statuses UNIQUE(waba, phone_id, message_id, status). Meta retries are idempotent.
- An inbound links to a W1 identity only when exactly one identity has phone `+<wa_id>`. Unknown numbers are stored unlinked and are **never** created/approved as leads.
- Business-scoped user IDs (BSUID, Meta 2026; `messages[].from_user_id`, `statuses[].recipient_user_id`, format `CC.<≤128 alnum>` or parent `CC.ENT.<…>`): Meta may omit `from`/`wa_id`/`recipient_id` for username users. A BSUID-only message is stored with `user_id`, unlinked, no phone guessed, no lead; it does **not** open the 24h window for the phone send path (sending to a BSUID via `recipient` is next stage).
- Text body kept; image stores media id/mime/caption only (no download); other types recorded by type only.
- Statuses advance outbound forward only (sent→delivered→read; failed terminal). A status must match the outbound `wa_id`, or carry only a BSUID (phone omitted) for the Meta id of our own send.
- Early statuses: Meta can push `sent/delivered/failed` before the send HTTP response returns. Statuses are always stored; the status path and the send path take a per-message advisory lock, and when Send records the Meta id it reconciles every stored status in the same transaction (duplicates also re-reconcile).
- Logging: the webhook path is in `IsAuthSecretPath`, so query (verify token) and Referer are stripped from access logs; no raw body or token is logged.

## Send `POST /api/okwhip/whatsapp/cloud/send` (admin, same-origin, `X-Okwhip-Login`)
- `confirm=true`, `idempotency_key` 8–128; same key + different input → conflict; same key → replay result (one HTTP POST max).
- Under the suppression lock + W1 workspace lock: identity must pass existing W1 policy (`DraftAllowed`: not blocked/opted-out/company excluded/domain suppressed) and have a recorded phone; draft must be the identity's own `text` draft, status draft, purpose service.
- 24h window: latest trusted inbound `meta_timestamp` for same WABA/phone ID/wa_id within 24h and not in the future.
- Network only through the broker (`brokerhttp` purpose `whatsapp`); without broker the send refuses (no direct egress).
- Outcome: `accepted` (Meta message id); `failed` only when Meta answered a definite 4xx rejection (numeric code kept); `unknown` when receipt cannot be disproved (network error/EOF after the request, timeout, 408/409, 5xx, success without a readable id). Unknown is shown as 发送结果未确认; the same idempotency key replays it, nothing retries automatically and the UI asks not to resend.

## Broker rule (`deploy/local-ai/broker/whatsapp_operations.py`)
Exactly `POST https://graph.facebook.com/v26.0/{phone-id}/messages`, no query, `Authorization: Bearer`, JSON ≤ 32 KiB without duplicate keys, body exactly `{messaging_product, recipient_type:individual, to, type:text, text:{preview_url:false, body≤4096}}`. Anything else `WHATSAPP_OPERATION_REFUSED`.

## For Root to review before release
- Broker runtime/tunnel: egress allow for `graph.facebook.com:443` only for purpose `whatsapp`.
- Public reachability of the webhook path through the existing console ingress (POST body 3 MiB) and that no proxy logs the query string.
- Tables are created at init (`okwhip_whatsapp_cloud_inbound/outbound/statuses`).

## Next stage (not done here)
Template messages (outside 24h), media download/send, interactive/button messages, Embedded Signup / phone registration, business profile, calling, read receipts sending, multi-number, inbound → automatic draft/AI triage. Real sending is **not connected** until the owner fills credentials, Root enables broker egress and the switches are turned on.
