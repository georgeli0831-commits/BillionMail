import { instance } from '@/api'

export type ABVariant = 'A' | 'B'

export interface ABMailReceipt {
	position: number
	email: string
	state: string
	provider_id?: string
	accepted_at?: number
	opened_at?: number
	clicked_at?: number
}

export interface ABMailVariant {
	variant: ABVariant
	task_id: number
	template_sha256?: string
	recipients: ABMailReceipt[]
}

export interface ABMailRun {
	id: number
	a_only?: boolean // Older two-version runs omit the field.
	consent_reference: string
	created_at: number
	expires_at: number
	closed_at: number
	canary_verified_at: number
	canary_provider_id: string
	canary_spf?: string
	canary_dkim?: string
	canary_dmarc?: string
	b_not_before: number
	variants: ABMailVariant[]
}

interface ABMailStatus {
	enabled: boolean
	run?: ABMailRun
}

interface ABMailPrepare {
	a_only: boolean
	recipients: string[]
	consent_reference: string
	confirmed: boolean
	template_a_id: number
	template_b_id: number
	sender: string
	postal_address: string
	idempotency_key: string
}

export interface ABMailPreview {
	run_id: number
	variant: ABVariant
	fingerprint: string
	template_sha256: string
	subject: string
	sender: string
	reply_to: string
	html: string
	postal_address: string
	recipients: string[]
	not_before: number
	track_open: boolean
	track_click: boolean
}

const abBase = '/okwhip/v1/sourcing/batches/mail_ab_'
const browser = { headers: { 'X-Okwhip-Login': '1' }, timeout: 25000 }

const post = <T>(path: string, data: object) => instance.post<T, T>(abBase + path, data, browser)

export const getABMailStatus = (id = 0) => post<ABMailStatus>('status', { id })
export const prepareABMail = (input: ABMailPrepare) => post<ABMailRun>('prepare', input)
export const closeABMail = (run_id: number) => post<ABMailRun>('close', { run_id, confirmed: true })
export const previewABMail = (run_id: number, variant: ABVariant) =>
	post<ABMailPreview>('preview', { run_id, variant })
export const queueABMail = ({ run_id, variant, fingerprint }: ABMailPreview) =>
	post<{ task_id: number; recipient_count: number }>('queue', {
		run_id,
		variant,
		fingerprint,
		confirmed: true,
	})
export const confirmABMailProof = (
	run_id: number,
	provider_id: string,
	proof_reference: string,
	headers: string
) => post<ABMailRun>('proof', { run_id, provider_id, proof_reference, headers, confirmed: true })
