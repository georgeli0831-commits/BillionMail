import { instance } from '@/api'

export interface LanguageVersion {
	template_id: number
	root_id: number
	parent_id: number
	locale: string
	name: string
	created_at: number
}
export interface TranslationModel {
	supplier_name: string
	model_id: string
	title: string
}
export interface TranslationRequest {
	template_id: number
	source_language: string
	target_language: string
	supplier_name: string
	model_id: string
	idempotency_key: string
}
export interface TranslationJob {
	key: string
	state: 'started' | 'completed' | 'failed'
	result_template_id: number
	error_code: string
	validation_reason?: string
}
export const languageVersions = (id: number) =>
	instance.get<LanguageVersion[], LanguageVersion[]>('/email_template/languages', {
		params: { id },
	})
export const translationModels = () =>
	instance.get<TranslationModel[], TranslationModel[]>('/email_template/translation_models')
export const translateTemplate = (request: TranslationRequest) =>
	instance.post<TranslationJob, TranslationJob>('/email_template/translate', request)
export const translationStatus = (key: string) =>
	instance.get<TranslationJob, TranslationJob>('/email_template/translation_status', {
		params: { key },
	})
export const languageTemplate = (id: number) =>
	instance.get<{ html_content: string }, { html_content: string }>('/email_template/get', {
		params: { id },
	})
