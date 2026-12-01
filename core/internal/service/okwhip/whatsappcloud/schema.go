package whatsappcloud

// SchemaStatements are additive and empty by default. Messages and statuses
// are unique within one WABA + phone-number boundary; identity_id is only an
// optional link to an existing workspace identity and never creates one.
// Since 2026 Meta may omit the phone number (wa_id/from/recipient_id) for
// users with a username and send only a business-scoped user ID (BSUID), so
// either the phone or the BSUID identifies the sender.
func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_cloud_inbound (
 id BIGSERIAL PRIMARY KEY, waba_id VARCHAR(20) NOT NULL, phone_number_id VARCHAR(20) NOT NULL,
 message_id VARCHAR(256) NOT NULL, wa_id VARCHAR(15) NOT NULL DEFAULT '', user_id VARCHAR(140) NOT NULL DEFAULT '', identity_id BIGINT,
 type VARCHAR(24) NOT NULL, text TEXT NOT NULL DEFAULT '', media_id VARCHAR(128) NOT NULL DEFAULT '',
 media_mime VARCHAR(100) NOT NULL DEFAULT '', caption TEXT NOT NULL DEFAULT '',
 meta_timestamp BIGINT NOT NULL, received_at BIGINT NOT NULL,
 UNIQUE(waba_id,phone_number_id,message_id),
 CHECK(wa_id<>'' OR user_id<>''))`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_cloud_inbound_window ON okwhip_whatsapp_cloud_inbound(waba_id,phone_number_id,wa_id,meta_timestamp)`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_cloud_inbound_recent ON okwhip_whatsapp_cloud_inbound(id DESC)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_cloud_outbound (
 id BIGSERIAL PRIMARY KEY, waba_id VARCHAR(20) NOT NULL, phone_number_id VARCHAR(20) NOT NULL,
 identity_id BIGINT NOT NULL, draft_id BIGINT NOT NULL, wa_id VARCHAR(15) NOT NULL, text TEXT NOT NULL,
 actor_id BIGINT NOT NULL, actor_label TEXT NOT NULL, idempotency_key VARCHAR(128) NOT NULL, input_hash CHAR(64) NOT NULL,
 status VARCHAR(16) NOT NULL, message_id VARCHAR(256) NOT NULL DEFAULT '', error_code VARCHAR(32) NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(actor_id,idempotency_key),
 CHECK(status IN ('sending','accepted','sent','delivered','read','failed','unknown')))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_whatsapp_cloud_outbound_message ON okwhip_whatsapp_cloud_outbound(waba_id,phone_number_id,message_id) WHERE message_id<>''`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_cloud_outbound_identity ON okwhip_whatsapp_cloud_outbound(identity_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_cloud_statuses (
 id BIGSERIAL PRIMARY KEY, waba_id VARCHAR(20) NOT NULL, phone_number_id VARCHAR(20) NOT NULL,
 message_id VARCHAR(256) NOT NULL, status VARCHAR(16) NOT NULL, recipient_id VARCHAR(15) NOT NULL DEFAULT '',
 recipient_user_id VARCHAR(140) NOT NULL DEFAULT '',
 error_code VARCHAR(32) NOT NULL DEFAULT '', meta_timestamp BIGINT NOT NULL, received_at BIGINT NOT NULL,
 UNIQUE(waba_id,phone_number_id,message_id,status),
 CHECK(recipient_id<>'' OR recipient_user_id<>''),
 CHECK(status IN ('sent','delivered','read','failed')))`,
	}
}
