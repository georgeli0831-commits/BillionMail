import { instance } from '@/api'

export type TaxonomyKind = 'company_type' | 'industry' | 'product'
export interface TaxonomyLabel {
	id: number
	version: number
	kind: TaxonomyKind
	label: string
	status: 'active' | 'archived'
	created_at: number
	updated_at: number
}
const base = '/okwhip/v1/sourcing/labels'
export const listTaxonomy = (kind: TaxonomyKind, query = '', offset = 0) =>
	instance.post<{ list: TaxonomyLabel[]; total: number }, { list: TaxonomyLabel[]; total: number }>(
		`${base}/list`,
		{ kind, query, limit: 50, offset }
	)
export const saveTaxonomy = (kind: TaxonomyKind, label: string, key: string) =>
	instance.post<TaxonomyLabel, TaxonomyLabel>(`${base}/save`, { kind, label, idempotency_key: key })
export const archiveTaxonomy = (item: TaxonomyLabel, key: string) =>
	instance.post<TaxonomyLabel, TaxonomyLabel>(`${base}/archive`, {
		id: item.id,
		version: item.version,
		idempotency_key: key,
	})
