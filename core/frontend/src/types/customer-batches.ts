export interface CustomerBatch {
	counts_known: boolean
	id: number
	batch_date: string
	daily_sequence: number
	name: string
	family: string
	provider: string
	model: string
	operation: string
	origin_kind: string
	origin_id: string
	source_name: string
	strategy_id: number
	status: string
	storage_mode: string
	new_count: number
	reused_count: number
	review_count: number
	conflict_count: number
	failed_count: number
	unprocessed_count: number
	cancelled_count: number
	unknown_count: number
	result_count: number
	created_at: number
}
export interface BatchCompany {
	id: number
	name: string
	domain: string
	status: string
}
