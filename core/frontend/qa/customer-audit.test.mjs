// Okwhip modification, 2026-12-01: customer data audit UI.
import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parse, compileScript } from 'vue/compiler-sfc'
import { moduleAt } from './local-ai-fixtures.mjs'

test('every audit write carries the console header; reads never do', async () => {
	const calls = []
	const instance = {
		get: async (url, config) => (calls.push(['get', url, config]), {}),
		post: async (url, body, config) => (calls.push(['post', url, body, config]), {}),
	}
	const api = await moduleAt('../api/modules/customer-audit.ts', { '@/api': { instance } })
	await api.getAuditOverview()
	await api.createAuditRun({ kinds: ['company'] }, 'run-0123456789abcdef')
	await api.stepAuditRun(1)
	await api.cancelAuditRun(1)
	await api.getAuditRun(1)
	await api.listAuditFindings({ run_id: 1 })
	await api.decideAuditFinding({ finding_id: 1, finding_version: 1, decision: 'link', canonical_id: 2, idempotency_key: 'decide-0123456789ab' })
	await api.suggestAudit({ run_id: 1, supplier: 's', model: 'm' })
	await api.autoCleanAudit(1)
	await api.undoAuditAction(1, 'undo-0123456789abcd')
	for (const call of calls) {
		assert.ok(call[1].startsWith('/okwhip/customer-audit/'))
		if (call[0] === 'post') assert.equal(call[3].headers['X-Okwhip-Login'], '1')
	}
	assert.equal(calls.filter(c => c[0] === 'post').length, 7)
	assert.equal(calls[1][2].idempotency_key, 'run-0123456789abcdef')
})

test('labels: progress never claims completion early and rules limit the offered actions', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	assert.equal(labels.progressPercent({ total: 200, processed: 200, state: 'pairing' }), 99)
	assert.equal(labels.progressPercent({ total: 200, processed: 50, state: 'scanning' }), 25)
	assert.equal(labels.progressPercent({ total: 0, processed: 0, state: 'completed' }), 100)
	const base = { status: 'open', reasons: [], kind: 'company' }
	assert.deepEqual([...labels.allowedDecisions(base)], ['archive', 'link', 'dismiss'])
	assert.deepEqual([...labels.allowedDecisions({ ...base, kind: 'whatsapp_identity' })], ['link', 'dismiss'])
	assert.deepEqual([...labels.allowedDecisions({ ...base, kind: 'contact', reasons: ['same_email_in_different_groups_never_auto'] })], ['link', 'dismiss'])
	assert.deepEqual([...labels.allowedDecisions({ ...base, status: 'archived' })], [])
	assert.match(labels.reasonLabel('different_whatsapp_accounts_never_merged'), /不混用/)
})

test('audit page compiles and states the scope boundary', async () => {
	const url = new URL('../src/views/outreach/audit/index.vue', import.meta.url)
	const source = await fs.readFile(url, 'utf8')
	const parsed = parse(source, { filename: fileURLToPath(url) })
	assert.deepEqual(parsed.errors, [])
	assert.ok(compileScript(parsed.descriptor, { id: 'customer-audit', inlineTemplate: true }).content.length > 100)
	assert.match(source, /不会自动执行/)
	assert.match(source, /不自动重试/)
})

test('company detail hides archived duplicate contacts from the list and the approval picker', async () => {
	const path = fileURLToPath(new URL('../src/views/outreach/sourcing/CompanyDetail.vue', import.meta.url))
	const source = await fs.readFile(path, 'utf8')
	const { descriptor } = parse(source)
	compileScript(descriptor, { id: 'company-detail' })
	const template = descriptor.template.content
	assert.ok(descriptor.scriptSetup.content.includes('!contact.audit_archived'))
	assert.ok(template.includes('v-for="contact in listedContacts"'))
	assert.ok(template.includes('listedContacts.map(contact =>'))
	assert.ok(!template.includes('detail.contacts'), 'no view of contacts may bypass the archive filter')
})

test('quality findings can only be dismissed and every reason has a label', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	assert.deepEqual([...labels.allowedDecisions({ status: 'open', reasons: ['invalid_email'], kind: 'company', class: 'quality' })], ['dismiss'])
	for (const reason of ['missing_website', 'no_evidence', 'invalid_email', 'invalid_phone', 'email_domain_mismatch']) {
		assert.notEqual(labels.reasonLabel(reason), reason)
	}
	assert.ok(labels.classLabels.quality)
})

test('import sources render as plain text with rows, facts and origin', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	const line = labels.sourceText({ batch_id: 9, source_name: 'Synthetic customs', source_kind: 'customs', file_name: 'customs.csv', rows: 2, first_row: 1, facts: 1, origin: 'evidence_sources' })
	assert.equal(line, '#9 Synthetic customs（customs.csv）· 第 1 行起共 2 行，1 条事实 · 导入事实已逐条关联')
	const legacy = labels.sourceText({ batch_id: 3, source_name: '', source_kind: 'customs', file_name: 'a.csv', rows: 1, first_row: 0, facts: 0, origin: 'company_batch' })
	assert.equal(legacy, '#3 a.csv（a.csv）· 1 行 · 原始导入批次')
})

test('budget summary says what is used, reserved and uncertain', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	const text = labels.budgetText({ calls: 50, tokens: 150000, used_calls: 3, used_tokens: 2400, reserved_calls: 1, reserved_tokens: 1300, uncertain_calls: 1, paused: false })
	assert.equal(text, 'AI 整任务预算：调用 3/50（预留 1），token 2400/150000（预留 1300），其中 1 次未返回用量、按预留计')
})

test('AI model defaults to an enabled choice and the page links to model settings', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	assert.equal(labels.defaultModelKey(['deepseek\nflash', 'qwen\nplus'], 'qwen\nplus'), 'qwen\nplus')
	assert.equal(labels.defaultModelKey(['deepseek\nflash'], 'gone\nmodel'), 'deepseek\nflash')
	assert.equal(labels.defaultModelKey([], null), null)
	const path = fileURLToPath(new URL('../src/views/outreach/audit/index.vue', import.meta.url))
	const source = await fs.readFile(path, 'utf8')
	assert.ok(source.includes('<router-link to="/settings/ai-model">模型设置</router-link>'))
	assert.ok(source.includes('defaultModelKey('))
})

test('the filtered scope reuses D4 recorded-field filters and names the unsupported ones', async () => {
	const labels = await moduleAt('outreach/audit/labels.ts', {})
	const strategy = {
		schema_version: 2,
		include_all: [{ term: 'cream', match: 'exact' }],
		include_any: [],
		exclude: [],
		countries: ['US'],
		states: [],
		company_types: ['bakery'],
		company_type_labels: ['Pastry supply'],
		industries: ['Food service'],
		size_bands: [],
		purchase: { from: '2026-01-01', to: '', products: ['cream chargers'], hs_codes: [], min_shipments: 0 },
		website: 'required',
		public_email: 'any',
		min_evidence_completeness: 0,
	}
	const { recorded, skipped } = labels.recordedFromStrategy(strategy)
	assert.deepEqual(
		{ ...recorded },
		{ countries: ['US'], company_types: ['bakery'], company_type_labels: ['Pastry supply'], industries: ['Food service'], products: ['cream chargers'] }
	)
	assert.deepEqual([...skipped], [labels.unsupportedD4Labels[0], labels.unsupportedD4Labels[1], labels.unsupportedD4Labels[4]])
	assert.deepEqual({ ...labels.recordedPayload({ countries: [' ', 'CA '], products: [] }) }, { countries: ['CA'] })
	// The page shows the unsupported list and sends the D4 fields.
	const page = await fs.readFile(fileURLToPath(new URL('../src/views/outreach/audit/index.vue', import.meta.url)), 'utf8')
	assert.match(page, /未支持、不会沿用的 D4 条件/)
	assert.match(page, /\.\.\.recordedPayload\(recorded\)/)
})

test('classification evidence is listed and a cut display says so', async () => {
	const { evidenceLines, evidenceHeading } = await import('../src/views/outreach/audit/labels.ts')
	const summary = {
		classification_evidence: [{ id: 9, field: 'industry', value: 'Automotive', label: 'fact', sourced: true, verdict: 'conflict' }],
		classification_evidence_total: 102,
		classification_evidence_truncated: true,
	}
	assert.deepEqual(evidenceLines(summary), ['证据 #9 industry = Automotive（fact）：矛盾'])
	assert.match(evidenceHeading(summary), /共 102 条，已全部比对；这里只显示 1 条/)
	assert.equal(evidenceHeading({ ...summary, classification_evidence_truncated: false }).includes('只显示'), false)
	assert.deepEqual(evidenceLines({}), [])
})
