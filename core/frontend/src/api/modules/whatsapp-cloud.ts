// Okwhip modification, 2026-12-01: WhatsApp Business Cloud API (official).
// Secrets are write-only; reads report has_* flags only.
import { instance } from '@/api'

export interface CloudSettings {
	enabled: boolean
	send_enabled: boolean
	phone_number_id: string
	waba_id: string
	has_access_token: boolean
	has_app_secret: boolean
	has_verify_token: boolean
	webhook_url: string
	graph_version: string
	receive_ready: boolean
	send_ready: boolean
	updated_at: number
	/** Present only in the save response that generated it. */
	verify_token?: string
}

export interface CloudSettingsSave {
	enabled: boolean
	send_enabled: boolean
	phone_number_id: string
	waba_id: string
	access_token?: string
	app_secret?: string
	clear_access_token?: boolean
	regenerate_verify_token?: boolean
	password: string
}

export interface CloudInbound {
	id: number
	/** Empty when Meta sent only a business-scoped user ID (username users). */
	wa_id: string
	user_id: string
	identity_id: number
	type: string
	text: string
	media_id: string
	media_mime: string
	caption: string
	meta_timestamp: number
	received_at: number
	window_open: boolean
}

export interface CloudOutbound {
	id: number
	identity_id: number
	draft_id: number
	wa_id: string
	text: string
	status: 'sending' | 'accepted' | 'sent' | 'delivered' | 'read' | 'failed' | 'unknown'
	message_id: string
	error_code: string
	created_at: number
	updated_at: number
}

// Writes carry the header a cross-site form cannot send.
const json = { headers: { 'X-Okwhip-Login': '1' } }

export const getCloudSettings = () =>
	instance.get<CloudSettings, CloudSettings>('/okwhip/whatsapp/cloud/settings')

export const saveCloudSettings = (payload: CloudSettingsSave) =>
	instance.post<CloudSettings, CloudSettings>('/okwhip/whatsapp/cloud/settings/save', payload, {
		...json,
		fetchOptions: { successMessage: true },
	})

export const getCloudInbox = (limit: number, offset: number) =>
	instance.get<{ list: CloudInbound[]; total: number }, { list: CloudInbound[]; total: number }>(
		'/okwhip/whatsapp/cloud/inbox',
		{ params: { limit, offset } }
	)

export const getCloudSent = (identityID: number) =>
	instance.get<CloudOutbound[], CloudOutbound[]>('/okwhip/whatsapp/cloud/sent', {
		params: { identity_id: identityID },
	})

/** One explicit owner action sends at most once per idempotency key. */
export const sendCloudDraft = (identityID: number, draftID: number, idempotencyKey: string) =>
	instance.post<CloudOutbound, CloudOutbound>(
		'/okwhip/whatsapp/cloud/send',
		{ identity_id: identityID, draft_id: draftID, confirm: true, idempotency_key: idempotencyKey },
		{ ...json, fetchOptions: { successMessage: true } }
	)
