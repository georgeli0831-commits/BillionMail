// Plain-language labels and helpers for the customer data audit page.
import type { AuditAIBudget, AuditFinding, AuditImportSource, AuditKind, AuditRecordedFilters, AuditRun } from '@/api/modules/customer-audit'
import type { SourcingFilters } from '@/types/sourcing'

export const kindLabels: Record<AuditKind, string> = {
	company: '候选公司',
	prospect: '潜客',
	company_contact: '公司联系人',
	contact: '原版联系人',
	whatsapp_identity: 'WhatsApp 身份',
}

export const classLabels: Record<AuditFinding['class'], string> = {
	exact: '确定重复（可自动清理）',
	conflict: '冲突（需人工）',
	review: '待审（仅建议）',
	quality: '数据质量（单条记录）',
}

export const statusLabels: Record<AuditFinding['status'], string> = {
	open: '待处理',
	archived: '已归档',
	linked: '已标记同一实体',
	dismissed: '不是重复',
	stale: '数据已变，需重新审查',
}

export const runStateLabels: Record<AuditRun['state'], string> = {
	scanning: '扫描中',
	pairing: '配对中',
	completed: '已完成',
	failed: '失败',
	cancelled: '已取消',
}

const reasonText: Record<string, string> = {
	complete_canonical_copy_same_strategy: '同一策略下内容完全相同的副本',
	complete_canonical_copy_same_company: '同一公司下内容完全相同的联系人',
	complete_canonical_copy_same_group: '同一分组下仅大小写不同的同一邮箱',
	exact_copy_with_dependents: '内容相同，但副本带有历史关联，不能自动清理',
	has_prospect: '已转为潜客',
	has_whatsapp_identity: '已关联 WhatsApp 身份',
	contacts_differ: '联系人不同',
	referenced_by_prospect: '被潜客记录引用',
	same_strategy_name_domain_different_fields: '同策略、同名、同域名但字段不同',
	same_company_email_different_fields: '同公司同邮箱但字段不同',
	same_group_email_different_fields: '同分组同邮箱但字段不同',
	shared_email_across_companies: '不同公司共用邮箱',
	same_email_in_different_groups_never_auto: '同一邮箱在不同分组（各自订阅关系，不自动处理）',
	shared_phone: '共用电话',
	shared_user: '共用 WhatsApp 用户标识',
	different_whatsapp_accounts_never_merged: '属于不同 WhatsApp 账号，许可不混用、不归档',
	shared_email_across_prospects: '不同潜客共用邮箱',
	same_domain: '同域名',
	same_name_and_location: '同名同地区',
	similar_name: '名称相近',
	auto_refused: '自动清理时规则拒绝，转人工',
	missing_name: '缺少名称',
	missing_website: '缺少官网/域名',
	invalid_domain: '域名格式不正确',
	missing_country: '缺少国家',
	missing_state: '美国公司缺少州',
	no_evidence: '没有任何证据',
	evidence_without_source: '有证据缺少来源（网址、导入批次或多源导入链接都没有）',
	excluded_without_reason: '已排除但没有原因',
	contact_domain_mismatch: '联系人邮箱域名与公司官网不一致',
	invalid_email: '邮箱格式不正确',
	missing_email_source: '邮箱缺少来源',
	verification_invalid: '邮箱验证结果为无效',
	email_domain_mismatch: '邮箱域名与所属公司官网不一致',
	missing_company: '所属公司不存在',
	missing_group: '没有所属分组',
	invalid_phone: '电话不是国际格式（+国家码）',
	blocked_without_reason: '已屏蔽但没有原因',
	unclassified_company_type: '企业类型未分类（unknown），需人工核实',
	missing_industry: '缺少行业',
	missing_products: '缺少相关产品',
	unsourced_company_type: '企业类型没有带来源的事实证据',
	unsourced_industry: '行业没有带来源的事实证据',
	unsourced_products: '产品没有带来源的事实证据',
	conflicting_company_type: '有来源的证据与记录的企业类型矛盾，需人工核实',
	conflicting_industry: '有来源的证据与记录的行业矛盾，需人工核实',
	conflicting_products: '有来源的产品证据都与记录的产品不符，需人工核实',
	strategy_mismatch: '与所属策略版本的 D4 条件不符',
	strategy_unverified: '缺少字段，无法确认是否符合所属策略',
}

export const reasonLabel = (reason: string) =>
	reasonText[reason] || (reason.startsWith('differs:') ? '字段不同：' + reason.slice(8) : reason)

export const progressPercent = (run: Pick<AuditRun, 'total' | 'processed' | 'state'>) => {
	if (run.state === 'completed') return 100
	if (!run.total) return run.state === 'pairing' ? 99 : 0
	return Math.min(99, Math.floor((run.processed / run.total) * 100))
}

export const newKey = (prefix: string) => {
	const bytes = new Uint8Array(12)
	crypto.getRandomValues(bytes)
	return prefix + '-' + Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
}

/** Which actions a finding offers; the server re-checks every rule. */
export const allowedDecisions = (finding: AuditFinding): ('archive' | 'link' | 'dismiss')[] => {
	if (finding.status !== 'open') return []
	// Quality issues are fixed in the owning module; here they can only be marked handled.
	if (finding.class === 'quality') return ['dismiss']
	if (finding.kind === 'whatsapp_identity' || finding.kind === 'prospect') return ['link', 'dismiss']
	if (finding.reasons.includes('same_email_in_different_groups_never_auto')) return ['link', 'dismiss']
	return ['archive', 'link', 'dismiss']
}

const originText: Record<AuditImportSource['origin'], string> = {
	evidence_sources: '导入事实已逐条关联',
	import_members: '导入批次成员',
	company_batch: '原始导入批次',
}

/** One line per import source, plain text only (file names are not links). */
export const sourceText = (source: AuditImportSource) => {
	const name = source.source_name || source.file_name || '导入批次'
	const rows = source.first_row ? `第 ${source.first_row} 行起共 ${source.rows} 行` : `${source.rows} 行`
	const facts = source.facts ? `，${source.facts} 条事实` : ''
	return `#${source.batch_id} ${name}（${source.file_name || '无文件名'}）· ${rows}${facts} · ${originText[source.origin] || source.origin}`
}

export const fieldText = (value: unknown) => {
	if (value === null || value === undefined || value === '') return '—'
	if (typeof value === 'object') return JSON.stringify(value)
	return String(value)
}

const verdictText: Record<string, string> = {
	match: '一致',
	conflict: '矛盾',
	other_product: '其他产品',
	unrecorded: '公司未记录该字段',
	unsourced: '无来源（推断或未知不算佐证）',
}
/** Existing classification evidence on a quality finding, one line per row. */
export const evidenceLines = (summary: Record<string, unknown>) => {
	const rows = summary.classification_evidence
	if (!Array.isArray(rows)) return []
	return rows.map(
		(r: { id: number; field: string; value: string; label: string; verdict: string }) =>
			`证据 #${r.id} ${r.field} = ${r.value || '—'}（${r.label || 'unknown'}）：${verdictText[r.verdict] || r.verdict}`
	)
}
/** Every row is evaluated; the display is bounded and says when it was cut. */
export const evidenceHeading = (summary: Record<string, unknown>) => {
	const shown = Array.isArray(summary.classification_evidence) ? summary.classification_evidence.length : 0
	const total = Number(summary.classification_evidence_total ?? shown)
	return summary.classification_evidence_truncated === true
		? `分类证据：共 ${total} 条，已全部比对；这里只显示 ${shown} 条（矛盾优先）`
		: `分类证据：共 ${total} 条，已全部比对`
}

/** Plain summary of a run's whole AI budget. */
export const budgetText = (b: AuditAIBudget) =>
	`AI 整任务预算：调用 ${b.used_calls}/${b.calls}（预留 ${b.reserved_calls}），token ${b.used_tokens}/${b.tokens}（预留 ${b.reserved_tokens}）` +
	(b.uncertain_calls ? `，其中 ${b.uncertain_calls} 次未返回用量、按预留计` : '')

/** The saved choice when it is still enabled, else the first enabled model, else none. */
export const defaultModelKey = (enabled: string[], saved: string | null) =>
	saved && enabled.includes(saved) ? saved : enabled[0] ?? null

// D4 conditions the audit scope reuses, and those it does not. The second
// list is shown on the page so a filtered run never claims more than it does.
export const recordedFieldLabels: Record<keyof AuditRecordedFilters, string> = {
	countries: '国家 / 地区',
	states: '州 / 省',
	company_types: '企业类型',
	company_type_labels: '自定义企业类型（手动值）',
	industries: '行业',
	size_bands: '企业规模',
	products: '相关采购产品',
	hs_codes: 'HS 编码',
}
export const unsupportedD4Labels = [
	'关键词（必须全部包含 / 至少包含一项 / 排除）',
	'网站有无',
	'公开企业邮箱有无',
	'最低证据完整度',
	'采购日期区间',
	'最少出货次数',
]

const cleanList = (values?: string[]) => (values || []).map(v => v.trim()).filter(Boolean)

// Only non-empty lists are sent; an empty object means no D4 condition.
export const recordedPayload = (f: AuditRecordedFilters): AuditRecordedFilters => {
	const out: AuditRecordedFilters = {}
	for (const key of Object.keys(recordedFieldLabels) as (keyof AuditRecordedFilters)[]) {
		const list = cleanList(f[key])
		if (list.length) out[key] = list
	}
	return out
}

// Copies a strategy's D4 filters: the reused ones, plus the names of the set
// conditions that the audit cannot reuse and therefore did not copy.
export const recordedFromStrategy = (filters: SourcingFilters) => {
	const recorded = recordedPayload({
		countries: filters.countries,
		states: filters.states,
		company_types: filters.company_types,
		company_type_labels: filters.company_type_labels,
		industries: filters.industries,
		size_bands: filters.size_bands,
		products: filters.purchase?.products,
		hs_codes: filters.purchase?.hs_codes,
	})
	const skipped: string[] = []
	if (filters.include_all?.length || filters.include_any?.length || filters.exclude?.length) skipped.push(unsupportedD4Labels[0])
	if (filters.website && filters.website !== 'any') skipped.push(unsupportedD4Labels[1])
	if (filters.public_email && filters.public_email !== 'any') skipped.push(unsupportedD4Labels[2])
	if (filters.min_evidence_completeness > 0) skipped.push(unsupportedD4Labels[3])
	if (filters.purchase?.from || filters.purchase?.to) skipped.push(unsupportedD4Labels[4])
	if (filters.purchase?.min_shipments > 0) skipped.push(unsupportedD4Labels[5])
	return { recorded, skipped }
}
