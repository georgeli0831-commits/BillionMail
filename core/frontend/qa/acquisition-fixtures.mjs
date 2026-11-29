import { defaultConfig } from '../src/views/outreach/sourcing/state.ts'
import {
	acquisitionSnapshot,
	defaultChannelFilters,
} from '../src/views/whatsapp/acquisition/filter-state.ts'
import { AcquisitionSession } from '../src/views/whatsapp/acquisition/session.ts'
export const strategy = () => ({
	id: 7,
	version: 3,
	name: 'Synthetic acquisition',
	status: 'active',
	config: defaultConfig(),
	created_at: 1,
	updated_at: 1,
})
export const input = () =>
	acquisitionSnapshot(strategy(), defaultConfig().filters, defaultChannelFilters(), 20)
export const run = (extra = {}) => ({
	id: 'a'.repeat(32),
	version: 1,
	strategy_id: 7,
	strategy_version: 3,
	strategy_name: 'Synthetic acquisition',
	filters: defaultConfig().filters,
	filters_overridden: false,
	channel_filters: defaultChannelFilters(),
	source: 'whatsapp_import_pool',
	status: 'completed',
	applied: ['channel.availability'],
	unsupported: [],
	counts: { scanned: 3, matched: 1, unknown: 1, failed: 1, excluded: 0, omitted: 0 },
	scan_cap: 100,
	limit: 20,
	pages_used: 1,
	result_pages: 2,
	budget_used: { search_queries: 0, web_pages: 0, model_calls: 0, tokens: 0, local_rows: 3 },
	source_truncated: false,
	truncation_reason: '',
	created_at: 1,
	updated_at: 1,
	...extra,
})
export const page = (extra = {}) => ({
	run: run(),
	hits: [],
	unknowns: [],
	next_cursor: 'synthetic-server-hmac-first',
	total: 2,
	...extra,
})
export const deferred = () => {
	let resolve, reject
	const promise = new Promise((yes, no) => {
		resolve = yes
		reject = no
	})
	return { promise, resolve, reject }
}
export function setup(overrides = {}, changed = () => {}) {
	const api = {
		start: async () => page(),
		get: async () => run(),
		results: async () => page(),
		...overrides,
	}
	return { api, session: new AcquisitionSession(api, changed) }
}
