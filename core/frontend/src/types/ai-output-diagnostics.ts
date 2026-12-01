export const aiOutputErrorLabels = {
	JSON_SYNTAX: '模型返回的内容不是完整 JSON',
	JSON_ENCODING: '模型返回的字符编码无效',
	JSON_TYPE: 'JSON 字段类型不符合要求',
	JSON_FIELD_NAME: 'JSON 属性名称不符合固定格式',
	JSON_DUPLICATE_FIELD: 'JSON 重复声明了同一属性',
	JSON_NULL: 'JSON 使用了不允许的空值',
	JSON_CONTRACT: 'JSON 不符合固定结构',
	OUTPUT_SIZE_LIMIT: '模型返回内容超过长度上限',
	FINDING_LIMIT: '单次发现数量超过上限',
	FIELD_NAME: '模型选择了不支持的研判字段',
	FIELD_DUPLICATE: '同一研判字段出现了多次',
	VALUE_BOUNDS: '字段值的长度或字符不符合限制',
	QUOTE_BOUNDS: '引文的长度或字符不符合限制',
	LABEL_UNKNOWN: '事实、推断或未知标签不符合要求',
	UNKNOWN_NOT_EMPTY: '未知项目仍填写了值、引文或来源',
	SOURCE_URL_NOT_SEEN: '引用来源不在本次送入模型的网页中',
	QUOTE_EMPTY: '有结论但缺少网页引文',
	VALUE_EMPTY: '有来源结论但字段值为空',
	QUOTE_NOT_VERBATIM: '引文与网页原文不完全一致',
	FACT_VALUE_NOT_VERBATIM: '事实值没有逐字出现在引文中',
	INFERENCE_LABEL_REQUIRED: '分类或解释必须标为推断',
	COMPANY_TYPE_UNKNOWN: '公司类型不在支持的分类中',
	ENTITY_ROLE_UNKNOWN: '公司角色不在支持的分类中',
	EMAIL_FACT_REQUIRED: '邮箱必须有逐字来源事实',
	CONTACT_FACT_REQUIRED: '联系方式必须有逐字来源事实',
	CONTACT_VALUE_NOT_VERBATIM: '联系方式没有逐字出现在引文中',
	CONTACT_SOURCE_NOT_COMPANY: '联系方式的来源不是该公司官网',
	CONTACT_TIME_INVALID: '联系方式来源的检索时间无效',
	CONTACT_VALUE_INVALID: '联系方式格式不符合要求',
	MODEL_RESPONSE_CHOICES: '模型返回的答案数量不是一个',
	MODEL_RESPONSE_FINISH_REASON: '模型没有正常结束本次答案',
	MODEL_RESPONSE_TOOL_CALLS: '模型返回了本功能不允许的工具调用',
} as const

export type AIOutputErrorReason = keyof typeof aiOutputErrorLabels

export const aiOutputWarningFields = {
	company_type: '公司类型',
	entity_role: '公司角色',
	industry: '行业',
	products: '产品',
	email: '邮箱',
	food_fit_reason: '食品业务匹配依据',
	purchase_signal_reason: '采购信号依据',
	phone: '电话',
	whatsapp_url: 'WhatsApp 链接',
} as const
export type AIOutputWarningField = keyof typeof aiOutputWarningFields
export type AISeparableOutputReason =
	| 'FACT_VALUE_NOT_VERBATIM'
	| 'QUOTE_NOT_VERBATIM'
	| 'SOURCE_URL_NOT_SEEN'
export interface AIOutputWarning {
	field: AIOutputWarningField
	reason: AISeparableOutputReason
}

export function safeAIOutputWarnings(warnings: unknown) {
	if (!Array.isArray(warnings)) return []
	return warnings.slice(0, 24).flatMap((item: unknown) => {
		if (
			!item ||
			typeof item !== 'object' ||
			Array.isArray(item)
		)
			return []
		const candidate = item as Record<string, unknown>
		if (
			typeof candidate.field !== 'string' ||
			typeof candidate.reason !== 'string' ||
			!Object.prototype.hasOwnProperty.call(aiOutputWarningFields, candidate.field) ||
			!['FACT_VALUE_NOT_VERBATIM', 'QUOTE_NOT_VERBATIM', 'SOURCE_URL_NOT_SEEN'].includes(candidate.reason)
		)
			return []
		const field = candidate.field as AIOutputWarningField
		const reason = candidate.reason as AISeparableOutputReason
		return [{ field, reason, fieldLabel: aiOutputWarningFields[field], text: aiOutputErrorText(reason) }]
	})
}

export function aiOutputErrorText(reason: unknown): string {
	if (typeof reason !== 'string' || !reason)
		return '此任务未记录细分原因；应先核对单家公司，避免重复整批调用。'
	if (!Object.prototype.hasOwnProperty.call(aiOutputErrorLabels, reason))
		return '校验原因代码未识别，请先核对版本。'
	return `${aiOutputErrorLabels[reason as AIOutputErrorReason]}（${reason}）`
}
