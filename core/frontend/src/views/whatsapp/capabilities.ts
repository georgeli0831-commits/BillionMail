export function whatsappCapability(data: unknown): boolean {
	if (typeof data !== 'object' || data === null || Array.isArray(data)) return false
	return (
		'okwhip_w1_enabled' in data &&
		data.okwhip_w1_enabled === true &&
		'okwhip_u3_enabled' in data &&
		data.okwhip_u3_enabled === true &&
		'okwhip_u1_enabled' in data &&
		data.okwhip_u1_enabled === true
	)
}
export function whatsappAcquisitionCapability(data: unknown): boolean {
	return (
		whatsappCapability(data) &&
		typeof data === 'object' &&
		data !== null &&
		'okwhip_w2_enabled' in data &&
		data.okwhip_w2_enabled === true
	)
}
