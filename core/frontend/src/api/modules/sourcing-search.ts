import { instance } from '@/api'
import type {
	SearchStartInput,
	SearchPage,
	SearchRun,
	SearchProviderStatus,
	DiscoveryInput,
	DiscoveryRun,
} from '@/types/sourcing-search'

const base = '/okwhip/v1/sourcing/search'
const post = <T>(path: string, input: object) => instance.post<T, T>(`${base}/${path}`, input)
export const startSourcingSearch = (input: SearchStartInput & { idempotency_key: string }) =>
	post<SearchPage>('start', input)
export const getSourcingSearch = (run_id: string) => post<SearchRun>('get', { run_id })
export const sourcingSearchResults = (input: { run_id: string; cursor: string; limit: number }) =>
	post<SearchPage>('results', input)
export const sourcingSearchProviderStatus = () => post<SearchProviderStatus>('provider_status', {})
export const startSourcingDiscovery = (input: DiscoveryInput, idempotency_key: string) =>
	post<DiscoveryRun>('discover', { input, idempotency_key })
export const getSourcingDiscovery = (run_id: string) =>
	post<DiscoveryRun>('discovery_get', { run_id })
