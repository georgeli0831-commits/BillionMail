import { instance } from '@/api'
import type {
	Strategy,
	StrategyConfig,
	CompanyInput,
	CompanyDetail,
	Company,
	Page,
	EvidenceInput,
	ContactInput,
	ImportInput,
	ImportPreview,
	ImportResult,
} from '@/types/sourcing'

const base = '/okwhip/v1/sourcing'
// The original Axios interceptor returns StandardRes.data, not AxiosResponse.
const post = <T>(path: string, data: object): Promise<T> =>
	instance.post<T, T>(`${base}/${path}`, data)
export const listStrategies = (limit = 50, offset = 0) =>
	post<Page<Strategy>>('strategies/list', { limit, offset })
export const getStrategy = (id: number, version = 0) =>
	post<Strategy>('strategies/get', { id, version })
export const createStrategy = (data: {
	name: string
	config: StrategyConfig
	idempotency_key: string
}) => post<Strategy>('strategies/create', data)
export const updateStrategy = (data: {
	id: number
	version: number
	name: string
	config: StrategyConfig
	status: string
	idempotency_key: string
}) => post<Strategy>('strategies/update', data)
export const listCompanies = (data: {
	strategy_id: number
	status: string
	query: string
	limit: number
	offset: number
}) => post<Page<Company>>('companies/list', data)
export const getCompany = (id: number) => post<CompanyDetail>('companies/get', { id })
export const createCompany = (data: {
	strategy_id: number
	strategy_version: number
	company: CompanyInput
	idempotency_key: string
}) => post<CompanyDetail>('companies/create', data)
export const updateCompany = (data: {
	id: number
	version: number
	company: CompanyInput
	idempotency_key: string
}) => post<CompanyDetail>('companies/update', data)
export const excludeCompany = (data: {
	id: number
	version: number
	reason: string
	idempotency_key: string
}) => post<CompanyDetail>('companies/exclude', data)
export const addEvidence = (data: {
	company_id: number
	version: number
	evidence: EvidenceInput
	idempotency_key: string
}) => post<CompanyDetail>('evidence/add', data)
export const addContact = (data: {
	company_id: number
	version: number
	contact: ContactInput
	idempotency_key: string
}) => post<CompanyDetail>('contacts/add', data)
export const previewImport = (input: ImportInput) =>
	post<ImportPreview>('imports/preview', { import: input })
export const commitImport = (input: ImportInput, key: string) =>
	post<ImportResult>('imports/commit', { import: input, idempotency_key: key })
export const approveCompany = (data: {
	id: number
	version: number
	contact_id: number
	confirm: true
	idempotency_key: string
}) => post<CompanyDetail>('companies/approve', data)
