import { instance } from '@/api'
import type { Page, Strategy } from '@/types/sourcing'
import type { CustomerBatch, BatchCompany } from '@/types/customer-batches'
const post = <T>(path: string, data: object): Promise<T> =>
	instance.post<T, T>(`/okwhip/v1/sourcing/${path}`, data)
export const listCustomerBatches = (data: {
	date: string
	family: string
	provider: string
	status: string
	origin_kind?: string
	origin_id?: string
	limit: number
	offset: number
}) => post<Page<CustomerBatch>>('batches/list', data)
export const listBatchCompanies = (id: number, offset = 0) =>
	post<Page<BatchCompany>>('batches/companies', { id, limit: 50, offset })
export const ensureCustomsStrategy = (idempotency_key: string) =>
	post<Strategy>('imports/default_strategy', { confirm: true, idempotency_key })
