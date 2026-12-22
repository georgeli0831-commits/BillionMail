import {
	maxBatchSize,
	personalizeSubject,
	personalizeText,
	type ContactInfo,
	type PersonalCopy,
} from './amanda.ts'
import { incompleteFields, readFields, type Letter } from './merge-copy.ts'
import type { MailDesign } from '../../mail-design/design.ts'

export interface AmandaExperimentPlan {
	copies: PersonalCopy[]
	variants: string[]
}

export const versionNames = ['A', 'B', 'C', 'D']

// Shuffle only the assignment, never the reviewed order or the recipients.
// The extra seats of uneven batches are also randomized across variants.
export function assignVersions(
	size: number,
	count: number,
	previous?: string[],
	random = Math.random
) {
	if (
		!Number.isInteger(count) ||
		count < 2 ||
		count > 4 ||
		!Number.isInteger(size) ||
		size < count ||
		size > maxBatchSize
	)
		throw new Error('每版至少需要一位收件人，请调整版数或人数。')
	const shuffle = (values: string[]) => {
		for (let i = values.length - 1; i > 0; i--) {
			const j = Math.floor(random() * (i + 1))
			;[values[i], values[j]] = [values[j], values[i]]
		}
		return values
	}
	const names = shuffle(versionNames.slice(0, count))
	const labels = shuffle(Array.from({ length: size }, (_, index) => names[index % count]))
	// Even with two recipients, an explicit reroll should change the split.
	if (previous?.length === size && labels.every((label, i) => label === previous[i])) {
		const other = labels.findIndex(label => label !== labels[0])
		;[labels[0], labels[other]] = [labels[other], labels[0]]
	}
	return labels
}

const encoder = new TextEncoder()

export function buildExperiment(
	base: PersonalCopy[],
	alternatives: Letter[],
	personFor: (recipient: string) => ContactInfo | undefined,
	previous?: string[],
	random = Math.random
): AmandaExperimentPlan {
	const variants = assignVersions(base.length, alternatives.length + 1, previous, random)
	const seen = new Set<string>()
	const drafts = alternatives.map((item, index) => {
		const subject = readFields(item.subject).trim()
		const body = readFields(item.body).replace(/\r\n?/g, '\n').trim()
		const name = versionNames[index + 1]
		if (!subject && !body) throw new Error(name + ' 版至少要修改标题或正文。')
		const key = JSON.stringify([subject, body])
		if (seen.has(key)) throw new Error(name + ' 版与其他版本重复，请修改后再分配。')
		seen.add(key)
		return { subject, body }
	})
	const addresses = new Set<string>()
	const changed = new Set<string>()
	let total = 0
	const copies = base.map((source, index) => {
		const id = source.recipient.trim().toLowerCase()
		if (!id || addresses.has(id)) throw new Error('请先移除重复或空白的收件地址。')
		addresses.add(id)
		const label = variants[index]
		const draft = drafts[versionNames.indexOf(label) - 1]
		const person = draft && personFor(source.recipient)
		const body = draft?.body ? personalizeText(draft.body, person).trim() : source.body
		const subject = draft?.subject
			? personalizeSubject(draft.subject, person, draft.body || body).trim()
			: source.subject
		if (
			!subject.trim() ||
			!body.trim() ||
			/[\r\n]/.test(subject) ||
			Array.from(subject).length > 160 ||
			encoder.encode(body).length > 32000 ||
			incompleteFields(subject + '\n' + body)
		)
			throw new Error(label + ' 版第 ' + (index + 1) + ' 封的内容不完整、过长或有未填变量。')
		if (subject !== source.subject || body !== source.body) changed.add(label)
		total += encoder.encode(subject + body).length
		if (total > 768 * 1024) throw new Error('分版后的邮件内容太大，请缩短正文或减少人数。')
		return { recipient: source.recipient, subject, body }
	})
	for (let i = 1; i <= drafts.length; i++) {
		if (!changed.has(versionNames[i]))
			throw new Error(versionNames[i] + ' 版与 A 版内容相同，请修改后再分配。')
	}
	return { copies, variants }
}

const rules = [
	{
		category: '用途',
		match:
			/\b(?:inhale|inhalation|laughing gas|whipp?ets?|party supplies|get high|recreational use)\b|吸入|娱乐用途|吸食/i,
		help: '仅介绍食品制备用途，删除可能暗示滥用的表述。',
	},
	{
		category: '年龄',
		match:
			/\b(?:1[0-9]|20)\s*(?:\+(?!\s*(?:flavou?rs?|sizes?|countries|units?|years? of experience)\b)|years? old and (?:up|over))|\b(?:all ages|no age limit|no age verification)\b|不限年龄|无需年龄验证|未成年(?:人)?可购买/i,
		help: '请核对年龄要求，避免与 21+ 提示冲突。',
	},
	{
		category: '承诺',
		match:
			/\b(?:guaranteed delivery|risk[- ]free|guaranteed profit|lowest price|instant results)\b|100\s*%\s*(?:safe|pure|guaranteed|安全)|绝对安全|全网最低|保证到货|零风险/i,
		help: '核实价格、时效和安全承诺，避免夸大。',
	},
	{
		category: '资质',
		match:
			/\b(?:FDA|USDA|EU|ISO)[\s-]*(?:approved|certified|compliant)\b|\b99\.\d+\s*%|官方认证|全美合法/i,
		help: '核实认证、纯度或适用范围，并保留依据。',
	},
	{
		category: '促销',
		match:
			/\b(?:act now|buy now|limited time only|free money|click here now)\b|[！!]{3,}|马上抢购|限时秒杀/i,
		help: '减少催促性措辞和连续感叹号。',
	},
	{
		category: '占位',
		match:
			/\{\{|\}\}|【联系人】|【公司】|\[(?:name|company|insert[^\]\n]{0,60})\]|\b(?:undefined|null|TODO)\b|\bDear\s*(?:there)?\s*[,，]/i,
		help: '替换遗留的变量或不完整称呼。',
	},
]

// A normal warning in a body, poster caption or signature is not an invitation.
const warning =
	/\b(?:do not inhale|never inhale|not for inhalation|not for recreational use)\b|请勿吸入|禁止吸入|不得吸入|严禁吸食|禁止吸食/gi
export interface CopyFinding {
	category: string
	help: string
	example: string
	count: number
}

export function inspectCopy(
	copies: PersonalCopy[],
	design?: MailDesign,
	footer?: string,
	variants?: string[]
): CopyFinding[] {
	const findings = new Map<string, CopyFinding>()
	const add = (category: string, help: string, example: string) => {
		const old = findings.get(category)
		if (old) old.count++
		else findings.set(category, { category, help, example, count: 1 })
	}
	function scan(source: string, where: string) {
		const text = source.normalize('NFKC').replace(warning, '')
		for (const rule of rules) {
			const match = rule.match.exec(text)
			if (match) add(rule.category, rule.help, where + '「' + match[0] + '」')
		}
	}
	copies.forEach((copy, i) => {
		const position = (variants?.[i] ? variants[i] + ' 版 · ' : '') + '第 ' + (i + 1) + ' 封'
		scan(copy.subject + '\n' + copy.body, position)
		if (/^\s*(?:re|fwd?)\s*:/i.test(copy.subject))
			add('标题', '首次联系时请勿让人误以为是回复或转发。', position)
	})
	design?.blocks.forEach((block, i) => {
		if (block.text) scan(block.text, '模板第 ' + (i + 1) + ' 块')
	})
	if (footer !== undefined) {
		const missing = [
			!/(?:culinary use only|food (?:preparation|use) only|仅供食品制备)/i.test(footer) &&
				'食品用途',
			!/(?:\b21\s*\+|21 岁及以上|21岁及以上)/i.test(footer) && '21+',
			!/(?:do not inhale|请勿吸入|禁止吸入)/i.test(footer) && '禁吸入',
			!/(?:unsubscribe|退订)/i.test(footer) && '退订',
		].filter(Boolean)
		if (missing.length)
			add('页脚', '请核实最终邮件中的安全声明和退订说明。', '未识别到' + missing.join('、'))
	}
	return Array.from(findings.values())
}
