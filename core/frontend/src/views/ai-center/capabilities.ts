export function aiCenterCapabilities(data: unknown) {
	if (typeof data !== 'object' || data === null || Array.isArray(data))
		return { search: false, ai: false }
	const flags = data as Record<string, unknown>
	const sourcing = flags.okwhip_u1_enabled === true && flags.okwhip_u3_enabled === true
	return {
		search: sourcing && flags.okwhip_search_enabled === true,
		ai: sourcing && flags.okwhip_u5_enabled === true,
	}
}
