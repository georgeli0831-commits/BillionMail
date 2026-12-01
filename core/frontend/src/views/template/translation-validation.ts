const reasons: Record<string, string> = {
	OUTPUT_LIMIT: '模型结果超过大小限制或编码无效',
	JSON_INVALID: '模型结果不是要求的严格 JSON',
	JSON_EMPTY: '模型返回了空内容或只有空白',
	JSON_SYNTAX: '模型结果的 JSON 语法无效或不完整',
	JSON_TYPE: '模型结果的 JSON 字段类型不符合要求',
	JSON_UNKNOWN_FIELD: '模型结果包含翻译合同之外的字段',
	JSON_TRAILING: '模型结果包含多余内容',
	TEXT_COUNT: '翻译片段数量与原稿不一致',
	TEXT_ID_DUPLICATE: '翻译片段编号重复',
	TEXT_ID_MISSING: '缺少原稿的翻译片段',
	TEXT_INVALID: '翻译片段为空、过长或格式无效',
	NATIVE_ACTION: '模型试图新增模板动作',
	PROTECTED_COUNT: '数字、链接或占位符的数量发生变化',
	PROTECTED_VALUE: '数字、链接或占位符的值或顺序发生变化',
	RESULT_LIMIT: '合并后的邮件超过大小限制',
	NATIVE_ACTION_CHANGED: '原稿模板动作发生变化',
	UNKNOWN: '具体校验原因尚未确认',
}

export const translationValidationMessage = (reason?: string) =>
	(reason && Object.hasOwn(reasons, reason) && reasons[reason]) || ''
