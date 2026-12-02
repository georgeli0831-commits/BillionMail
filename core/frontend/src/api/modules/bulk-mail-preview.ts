import { instance } from '@/api'

export const MAX_MAIL_PREVIEW_COMPANIES = 50

export interface BulkMailPreviewRow {
	company_ids: number[]
	email: string
	status: string
	reason: string
	last_sent_at?: number
	history_source?: string
}

export interface BulkMailPreviewResult {
	batch_id: number
	rows: BulkMailPreviewRow[]
}

export interface BulkMailReviewSummary {
	id: number
	batch_id: number
	created_at: number
	created_by: number
	status: 'pending_review'
	recipient_count: number
}

export interface BulkMailReview extends BulkMailReviewSummary {
	snapshot: BulkMailPreviewResult
}

interface BulkMailReviewList {
	list: BulkMailReviewSummary[]
}

const base = '/okwhip/v1/sourcing/batches'

export const previewBulkMail = (batchId: number, companyIds: number[]) =>
	instance.post<BulkMailPreviewResult, BulkMailPreviewResult>(`${base}/mail_preview`, {
		batch_id: batchId,
		company_ids: companyIds,
	})

export const submitBulkMailReview = (
	batchId: number,
	companyIds: number[],
	idempotencyKey: string
) =>
	instance.post<BulkMailReview, BulkMailReview>(`${base}/mail_review_submit`, {
		batch_id: batchId,
		company_ids: companyIds,
		idempotency_key: idempotencyKey,
	})

export const listBulkMailReviews = (batchId: number) =>
	instance.post<BulkMailReviewList, BulkMailReviewList>(`${base}/mail_review_list`, {
		batch_id: batchId,
	})

export const getBulkMailReview = (id: number) =>
	instance.post<BulkMailReview, BulkMailReview>(`${base}/mail_review_get`, { id })
