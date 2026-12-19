import { instance } from '@/api'
import type { MailSenderIdentity } from './mail-provider'

export const MAX_MAIL_PREVIEW_COMPANIES = 50

export interface BulkMailPreviewRow {
	company_ids: number[]
	delivery_address?: string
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
	/** Local Amanda sheet only. Include the first ID and preserve sheet order. */
	review_ids?: number[]
	snapshot: BulkMailPreviewResult
	campaign?: BulkMailCampaignReceipt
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

export const previewManualBulkMail = (addresses: string) =>
	instance.post<BulkMailPreviewResult, BulkMailPreviewResult>(`${base}/mail_manual_preview`, {
		addresses,
	})

export const submitManualBulkMail = (addresses: string, idempotencyKey: string) =>
	instance.post<BulkMailReview, BulkMailReview>(`${base}/mail_manual_submit`, {
		addresses,
		idempotency_key: idempotencyKey,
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

export const listMyDirectReviews = () =>
	instance.post<BulkMailReviewList, BulkMailReviewList>(`${base}/mail_review_list`, {
		batch_id: 0,
		my_manual: true,
	})

export const getBulkMailReview = (id: number) =>
	instance.post<BulkMailReview, BulkMailReview>(`${base}/mail_review_get`, { id })

export interface BulkMailCampaignInput {
	review_id: number
	template_id: number
	subject: string
	sender: string
	postal_address: string
}

export interface BulkMailCampaignPreview {
	queue_allowed: boolean
	queue_block_reason: string
	body_text: string
	review_id: number
	template_name: string
	sender: MailSenderIdentity
	subject: string
	postal_address: string
	recipients: string[]
	fingerprint: string
}

export interface BulkMailCampaignReceipt {
	task_id: number
	recipient_count: number
}

export const previewBulkMailCampaign = (input: BulkMailCampaignInput) =>
	instance.post<BulkMailCampaignPreview, BulkMailCampaignPreview>(
		`${base}/mail_campaign_preview`,
		input
	)

export const queueBulkMailCampaign = (input: BulkMailCampaignInput, fingerprint: string) =>
	instance.post<BulkMailCampaignReceipt, BulkMailCampaignReceipt>(`${base}/mail_campaign_queue`, {
		...input,
		fingerprint,
		confirmed: true,
	})

export type BulkMailConsentSource = 'confirmed_form' | 'recipient_reply' | 'signed_agreement'

export interface BulkMailConsent {
	email: string
	state: 'none' | 'granted' | 'revoked'
	source?: BulkMailConsentSource | 'recipient_withdrawal' | 'system_unsubscribe'
	reference?: string
	occurred_at?: number
}

interface BulkMailConsentEvidence {
	email: string
	reference: string
	occurred_at: number
}

export const getBulkMailConsent = (email: string) =>
	instance.post<BulkMailConsent, BulkMailConsent>(`${base}/mail_consent_get`, { email })

export const recordBulkMailConsent = (
	input: BulkMailConsentEvidence & { source: BulkMailConsentSource; explicit: true }
) => instance.post<BulkMailConsent, BulkMailConsent>(`${base}/mail_consent_record`, input)

export const revokeBulkMailConsent = (input: BulkMailConsentEvidence) =>
	instance.post<BulkMailConsent, BulkMailConsent>(`${base}/mail_consent_revoke`, input)
