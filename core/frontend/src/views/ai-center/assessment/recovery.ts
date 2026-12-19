// Keep remediation labels local. A saved run may predate today's model or
// contain a code this UI does not recognize. Never display raw provider text.
export function assessmentGuidance(code: string) {
	switch (code) {
		case 'MODEL_OUTPUT_INVALID':
			return '模型输出没有通过证据校验。先核对公司官网和引用来源，只用一家复查。'
		case 'MODEL_OUTPUT_PARTIAL':
			return '已保留有依据的资料。请核对被忽略的字段，无需重跑整批。'
		case 'MODEL_NO_USABLE_FINDINGS':
			return '网页中未提取到可靠结论。可补充公司的公开产品页或联系页。'
		case 'ROBOTS_DENIED':
			return '网站禁止自动抓取。请保留已有资料，或选用允许访问的公开来源。'
		case 'ROBOTS_UNAVAILABLE':
			return '暂时无法确认网站抓取规则，已停止读取该页面。'
		case 'SOURCE_REFUSED':
		case 'NO_COMPANY_URL':
			return '请核对公司官网，填写允许访问的公开 HTTPS 网址。'
		case 'MODEL_OUTPUT_TRUNCATED':
			return '模型回复超出长度限制。请核对模型输出上限和任务额度。'
		case 'BUDGET_REACHED':
			return '已达到本次任务的限额。请检查策略预算并减少单次公司或网页数量。'
		case 'NOT_CONFIGURED':
		case 'FEATURE_DISABLED':
			return '请确认网页研究已启用，并选择已配置的模型。'
		case 'USAGE_UNCERTAIN':
			return '模型用量未确认。先核对供应商账单，避免重复计费。'
		case 'TIMEOUT':
		case 'SERVICE_UNAVAILABLE':
			return '网页或模型服务暂时不可用。请核对来源网址、模型连接和可用额度。'
		case 'VERSION_CONFLICT':
			return '公司资料或策略已经变化，请先重新读取。'
		case 'AUTHORIZATION_CHANGED':
			return '当前权限已变化，请联系管理员核实。'
		case 'IDENTITY_REVIEW_REQUIRED':
			return '公司身份需要人工核对，请查看证据与联系人。'
		case 'CANCELLED':
			return '任务已取消，已处理的结果仍可查看。'
		default:
			return '请先核对任务状态和已保存的证据。'
	}
}

export function assessmentSettings(code: string) {
	switch (code) {
		case 'BUDGET_REACHED':
			return { to: '/outreach/strategies', label: '查看开发策略' }
		case 'MODEL_OUTPUT_INVALID':
		case 'MODEL_OUTPUT_TRUNCATED':
		case 'NOT_CONFIGURED':
		case 'SERVICE_UNAVAILABLE':
		case 'TIMEOUT':
			return { to: '/settings/ai-model', label: '查看模型设置' }
	}
}

export function reviewCompany(companyID: number, strategyID: number) {
	if (![companyID, strategyID].every(id => Number.isSafeInteger(id) && id > 0)) return
	return {
		path: '/ai-center/assessment',
		query: { company_id: String(companyID), strategy_id: String(strategyID) },
	}
}
