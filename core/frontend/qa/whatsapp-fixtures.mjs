import { WhatsAppSession } from '../src/views/whatsapp/session.ts'
export const status = () => ({
	enabled: true,
	provider: 'cloud_api',
	mode: 'manual_workspace',
	connection_status: 'not_configured',
	can_send: false,
	official_window_status: 'unknown',
})
export const page = (list = [], total = list.length) => ({ list, total })
export const identity = (id = 1, version = 1, extra = {}) => ({
	id,
	version,
	company_id: id + 10,
	account_ref: 'sales',
	user_id: `manual-${id}`,
	phone: '',
	display_name: `Synthetic ${id}`,
	notes: '',
	consent_status: 'unknown',
	consent_source: '',
	consent_at: 0,
	consent_declared_by: '',
	blocked: false,
	block_reason: '',
	draft_allowed: true,
	draft_block_reason: '',
	official_window_status: 'unknown',
	last_official_inbound_at: 0,
	official_window_expires_at: 0,
	created_at: 10,
	updated_at: 10,
	...extra,
})
export const detail = (id = 1, version = 1, extra = {}) => ({
	identity: identity(id, version),
	company: {
		id: id + 10,
		version: 1,
		name: 'Synthetic company',
		domain: 'synthetic.example.invalid',
		status: 'candidate',
		domain_suppressed: false,
	},
	timeline: page(),
	drafts: page(),
	tasks: page(),
	...extra,
})
export const input = (extra = {}) => ({
	company_id: 0,
	query: '',
	consent_status: '',
	blocked_only: false,
	limit: 20,
	offset: 0,
	...extra,
})
export const note = text => ({ action: 'note', note: { direction: 'note', text, occurred_at: 0 } })
export const draft = text => ({
	action: 'draft',
	draft: {
		id: 0,
		version: 0,
		purpose: 'service',
		kind: 'text',
		text,
		caption: '',
		image_url: '',
		language: '',
	},
})
export const deferred = () => {
	let resolve, reject
	const promise = new Promise((yes, no) => {
		resolve = yes
		reject = no
	})
	return { promise, resolve, reject }
}
export async function ready(overrides = {}, changed = () => {}) {
	const api = {
		metadata: async () => status(),
		list: async () => page([identity()]),
		get: async id => detail(id),
		mutate: async command => ({
			identity: identity(command.id || 1, command.version + 1),
			related_id: 0,
		}),
		timeline: async () => page(),
		drafts: async () => page(),
		tasks: async () => page(),
		...overrides,
	}
	const session = new WhatsAppSession(api, changed)
	await session.metadata()
	await session.select(1)
	return { session, api }
}
