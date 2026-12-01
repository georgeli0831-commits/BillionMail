// Plain-language labels and helpers for the customer data audit page.
import type { AuditFinding, AuditKind, AuditRun } from '@/api/modules/customer-audit'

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
	if (finding.kind === 'whatsapp_identity' || finding.kind === 'prospect') return ['link', 'dismiss']
	if (finding.reasons.includes('same_email_in_different_groups_never_auto')) return ['link', 'dismiss']
	return ['archive', 'link', 'dismiss']
}

export const fieldText = (value: unknown) => {
	if (value === null || value === undefined || value === '') return '—'
	if (typeof value === 'object') return JSON.stringify(value)
	return String(value)
}
