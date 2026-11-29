import { instance } from '@/api'
import type { IssueInput } from '@/views/outreach/mcp/state'

const path = '/okwhip/v1/mcp'
export const listMcpClients = () => instance.get<never, unknown>(`${path}/clients`)
export const issueMcpToken = (params: IssueInput & { idempotency_key: string }) =>
	instance.post<never, unknown>(`${path}/issue`, params)
export const revokeMcpToken = (params: { id: number; confirm: true; idempotency_key: string }) =>
	instance.post<never, unknown>(`${path}/revoke`, params)
