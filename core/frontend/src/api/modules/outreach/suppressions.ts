import { instance } from '@/api'
import type { SuppressionInput } from '@/views/outreach/suppressions/state'

const path = '/okwhip/v1/suppressions'

export const listSuppressions = (params: { q: string; limit: number; offset: number }) =>
	instance.get(`${path}/list`, { params })

export const addSuppression = (params: SuppressionInput & { idempotency_key: string }) =>
	instance.post(`${path}/add`, params)

export const removeSuppression = (params: { id: number; confirm: true; idempotency_key: string }) =>
	instance.post(`${path}/remove`, params)

export const checkSuppression = (params: { recipient: string }) =>
	instance.post(`${path}/check`, params)
