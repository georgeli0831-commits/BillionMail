import type { PersonalCopy } from './amanda'
import type { MailDesign } from '../../mail-design/design'

// Small hand-labelled synthetic corpus. No customer text, remote inference,
// telemetry, fitting on user drafts or persistent cache. New examples belong
// here, not in the independent evaluation set.
const samples = {
	claim: [
		'We promise to double your revenue in a month',
		'Our offer will triple your sales without any risk',
		'This product guarantees huge profits for every distributor',
		'We guarantee your business will double its profits',
		'You will always earn more and never lose money',
		'Our prices are unbeatable anywhere in the world',
		'Your sales will double in just a few weeks',
		'We promise perfect results every single time',
		'You cannot lose money with our products',
		'We guarantee immediate success for your business',
		'Your profits will double when you sell our products',
		'We promise to double your earnings this month',
		'保证让您的销售额翻倍',
		'我们承诺一个月内利润翻倍',
		'使用我们的产品一定能赚大钱',
		'保证每个客户都能获得高额回报',
		'合作稳赚不赔没有任何风险',
		'我们的价格全球无人能比',
		'保证销量在短期内翻倍',
		'我们确保所有客户都能盈利',
		'所有产品永远不会出现问题',
		'一定让您轻松实现业绩翻番',
		'我们保证三个月内利润翻倍',
		'选择我们就能让您的利润翻倍',
	],
	pressure: [
		'Place your order immediately or lose this deal',
		'This is your last chance to order before the price goes up',
		'You must pay today or miss out on this offer',
		'Confirm your order right now before it is too late',
		'Only a few hours left to secure this exclusive price',
		'Order today or lose your discount forever',
		'You must respond immediately to keep this deal',
		'Last chance to grab this offer before it disappears',
		'Pay right away or we will cancel your discount',
		'Hurry and secure your order before time runs out',
		'You must place your order today to keep the special offer',
		'Send your payment now or lose your special discount',
		'请立刻付款否则就会失去优惠',
		'今天必须下单否则错过这个机会',
		'这是您最后一次享受折扣的机会',
		'赶紧抢购错过就没有了',
		'仅剩几个小时请立即锁定优惠',
		'马上确认订单否则价格就会上涨',
		'请马上付款过时不候',
		'现在不下单就永远失去这个折扣',
		'必须在今天之内回复才能保留优惠',
		'最后机会马上下单不要错过',
		'立刻付款才能保留优惠',
		'今天不付款就会失去优惠',
	],
	neutral: [
		'Please send your best price and minimum order quantity',
		'Could you confirm the price and availability today',
		'Please confirm your order details when convenient',
		'Thank you for your order and your business',
		'Our quotation is valid for a month',
		'We can offer a discount based on your order volume',
		'Please let us know your estimated monthly sales',
		'Reply today if you would like a copy of the catalog',
		'Please confirm the delivery date for our order',
		'Could you offer us a better price on this product',
		'We do not guarantee profits or business results',
		'We cannot promise to double your sales',
		'We cannot guarantee that your revenue will double',
		'There is no need to pay immediately',
		'Keep away from children and do not inhale',
		'For culinary use only adults aged 21 and over',
		'Stop using the product immediately if it is damaged',
		'Please read the safety instructions before use',
		'请提供最新报价和最小起订量',
		'麻烦今天确认一下交期和库存',
		'您方便时请回复订单信息',
		'请确认订单数量和价格',
		'我们可以根据采购量提供折扣',
		'请问订单现在可以付款吗',
		'本次报价有效期为一个月',
		'感谢您对我们产品的支持',
		'请提供最近一个月的销售额',
		'我们不保证利润翻倍',
		'我们不能承诺销售额会翻倍',
		'无需立即付款可先核对报价',
		'仅限食品制备请勿吸入',
		'仅供二十一岁及以上成年人购买',
		'如有损坏请立即停止使用',
		'请务必遵守产品使用安全说明',
	],
}

type Label = keyof typeof samples
type Vector = Map<string, number>
const labels = Object.keys(samples) as Label[]
const examples = labels.flatMap(label => samples[label].map(text => ({ label, text })))

function terms(text: string): Vector {
	const counts: Vector = new Map()
	const add = (term: string) => counts.set(term, (counts.get(term) || 0) + 1)
	let last = ''
	for (const word of text
		.normalize('NFKC')
		.toLowerCase()
		.match(/[a-z]+|[\u3400-\u9fff]+/g) ?? []) {
		if (/^[a-z]/.test(word)) {
			add(word)
			if (last) add(last + ' ' + word)
			last = word
		} else {
			// Character n-grams avoid requiring a third-party Chinese segmenter.
			last = ''
			for (const n of [2, 3]) for (let i = 0; i + n <= word.length; i++) add(word.slice(i, i + n))
		}
	}
	return counts
}

const corpus = examples.map(row => terms(row.text))
const df: Vector = new Map()
for (const doc of corpus) for (const term of doc.keys()) df.set(term, (df.get(term) || 0) + 1)

function normalized(counts: Vector): Vector {
	let sum = 0
	const vector: Vector = new Map()
	for (const [term, tf] of counts) {
		// Unseen terms still contribute to the norm so a single overlapping
		// word cannot dominate an otherwise unrelated sentence.
		const idf = 1 + Math.log((examples.length + 1) / ((df.get(term) || 0) + 1))
		const weight = (1 + Math.log(tf)) * idf
		vector.set(term, weight)
		sum += weight * weight
	}
	for (const [term, weight] of vector) vector.set(term, weight / Math.sqrt(sum))
	return vector
}

const postings = new Map<string, [number, number][]>()
corpus.forEach((doc, index) => {
	for (const [term, weight] of normalized(doc)) {
		const list = postings.get(term) ?? []
		list.push([index, weight])
		postings.set(term, list)
	}
})

// Nearest examples in TF-IDF cosine space, with a competing neutral class.
// These scores are similarities, not a probability of spam or delivery.
export function classifySentence(text: string) {
	const line = text.trim()
	// A bag of words cannot reliably disambiguate questions and negations.
	// Abstain here instead of treating quoted or denied promises as facts.
	if (
		line.length < 6 ||
		line.length > 320 ||
		/[?？]/.test(line) ||
		/\b(?:not|never|cannot|no need to|unable to)\s+(?:guarantee|promise|ensure|claim|pay|order|respond)\b|\b(?:won't|don't|can't)\b|并不|不(?:会|是|能|可|必|需要|承诺|保证)|无需|无法|请勿|严禁|禁止/i.test(
			line
		)
	)
		return
	const features = terms(line)
	if (features.size < 6) return
	const scores = new Float64Array(examples.length)
	for (const [term, weight] of normalized(features))
		for (const [index, w] of postings.get(term) ?? []) scores[index] += weight * w
	let best = 0
	for (let i = 1; i < scores.length; i++) if (scores[i] > scores[best]) best = i
	const { label, text: similar } = examples[best]
	if (label === 'neutral' || scores[best] < 0.46) return
	let rival = 0,
		support = 0
	examples.forEach((row, i) => {
		if (row.label !== label) rival = Math.max(rival, scores[i])
		else if (i !== best) support = Math.max(support, scores[i])
	})
	if (scores[best] - rival < 0.15 || (support < 0.13 && scores[best] < 0.7)) return
	return { label, similar }
}

export function classifyDrafts(copies: PersonalCopy[], design?: MailDesign, variants?: string[]) {
	const maxSentences = 3000
	const seen = new Set<string>()
	const hits = new Map<
		string,
		{ category: string; example: string; similar: string; help: string }
	>()
	let partial = false
	let budget = 256 * 1024
	function scan(source: string, where: string) {
		budget -= source.length
		if (budget < 0) {
			partial = true
			return
		}
		for (const sentence of source.match(/[^.?!。！？\r\n]+[?？]?/g) ?? []) {
			const text = sentence.trim()
			if (!text || seen.has(text)) continue
			if (seen.size >= maxSentences) {
				partial = true
				return
			}
			if (text.length > 320) {
				partial = true
				continue
			}
			seen.add(text)
			const result = classifySentence(text)
			if (!result || hits.has(result.label)) continue
			const claim = result.label === 'claim'
			hits.set(result.label, {
				category: claim ? '疑似过度承诺' : '疑似催促下单',
				example: where + '「' + text.slice(0, 90) + (text.length > 90 ? '…' : '') + '」',
				similar: result.similar,
				help: claim
					? '请改为有依据的事实，避免承诺客户一定获利。'
					: '请核实期限，给客户留出考虑时间。',
			})
		}
	}
	design?.blocks.forEach((block, i) => {
		if (block.text) scan(block.text, '模板第 ' + (i + 1) + ' 块')
	})
	for (const [i, copy] of copies.entries()) {
		const where = (variants?.[i] ? variants[i] + ' 版 · ' : '') + '第 ' + (i + 1) + ' 封'
		scan(copy.subject, where + '标题')
		scan(copy.body, where + '正文')
		if (budget < 0 || seen.size >= maxSentences) {
			if (i + 1 < copies.length) partial = true
			break
		}
	}
	return { hits: [...hits.values()], partial }
}
