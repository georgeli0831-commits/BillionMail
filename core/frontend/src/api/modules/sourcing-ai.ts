import { instance } from '@/api'
import type { AIRun, AIStartInput, AIResult, AIStatus } from '@/types/sourcing-ai'
const base = '/okwhip/v1/sourcing/ai'
const post = <T>(path: string, data: object): Promise<T> =>
	instance.post<T, T>(`${base}/${path}`, data)
export const sourcingAIMetadata = () => post<AIStatus>('metadata', {})
export const startSourcingAI = (data: { input: AIStartInput; idempotency_key: string }) =>
	post<AIRun>('start', data)
export const getSourcingAI = (data: { run_id: string }) => post<AIRun>('get', data)
export const resultSourcingAI = (data: { run_id: string }) => post<AIResult>('result', data)
export const cancelSourcingAI = (data: {
	run_id: string
	version: number
	idempotency_key: string
}) => post<AIRun>('cancel', data)
