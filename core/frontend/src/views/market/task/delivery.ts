// Only server-classified reasons may affect the labels. A provider policy refusal
// never means the contact's mailbox is invalid.
export const bounceLabels = {
	ali_frequency: '阿里限制发信频率',
	ali_spam: '阿里反垃圾拦截',
	invalid_address: '邮箱不存在',
	invalid_domain: '邮箱域名不存在',
	needs_review: '退信原因待核实',
	hard_bounce: '永久退信',
	soft_bounce: '临时退信',
	policy_rejection: '服务商策略拒收',
}
export interface Delivery {
	bounce_reason?: keyof typeof bounceLabels | ''
	bounced_at?: number
	replied_at?: number
}

export function validDelivery(row: Delivery) {
	return (
		(row.bounce_reason === undefined ||
			row.bounce_reason === '' ||
			(typeof row.bounce_reason === 'string' && Object.hasOwn(bounceLabels, row.bounce_reason))) &&
		[row.bounced_at, row.replied_at].every(
			n => n === undefined || (Number.isSafeInteger(n) && n >= 0 && n <= 253402300799)
		) &&
		(!row.bounced_at || !!row.bounce_reason)
	)
}

export function bounceLabel(row: Delivery) {
	return row.bounce_reason ? bounceLabels[row.bounce_reason] : ''
}

export const deliveryFilters = {
	bounced: '全部退信',
	limited: '阿里限制',
	invalid: '邮箱或域名无效',
	review: '其他退信待核实',
}

export type DeliveryFilter = keyof typeof deliveryFilters
export function deliveryMatches(row: Delivery | undefined, key: DeliveryFilter) {
	const reason = row?.bounce_reason
	if (!reason) return false
	const limited = reason === 'ali_frequency' || reason === 'ali_spam'
	const invalid = reason === 'invalid_address' || reason === 'invalid_domain'
	switch (key) {
		case 'bounced':
			return true
		case 'limited':
			return limited
		case 'invalid':
			return invalid
		case 'review':
			return !limited && !invalid
	}
}
