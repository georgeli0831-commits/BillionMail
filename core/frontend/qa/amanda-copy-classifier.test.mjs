import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import {
	classifyDrafts,
	classifySentence,
} from '../src/views/market/task/amanda-copy-classifier.ts'
import { inspectCopy } from '../src/views/market/task/amanda-experiment.ts'

// Handwritten holdout. Includes paraphrases beyond the vocabulary on purpose:
// the small local model must abstain instead of forcing a label.
const holdout = {
	claim: [
		'Our offer will triple your sales with no risk',
		'We promise to double your revenue in a single month',
		'You will double your profits in just a few weeks',
		'We ensure every buyer makes a fortune',
		'我们保证让您的门店销售额翻倍',
		'经销我们的产品一定能赚大钱',
		'这次合作稳赚不赔没有任何风险',
		'下周开始您就能躺着赚钱',
	],
	pressure: [
		'Order today or lose your exclusive discount forever',
		'Last chance to grab the offer before it disappears',
		'You must pay today or miss out on the deal',
		'Get in fast before stock is gone',
		'今天就必须下单否则错过这个机会',
		'赶紧抢购再错过就没有了',
		'请立刻付款否则就会失去这次优惠',
		'库存告急速度拍下',
	],
	neutral: [
		'Would you share a quotation for our next order?',
		'Please confirm the lead time for the first order',
		'Please send your quotation today if possible',
		'The price is valid through the end of the month',
		'Please confirm your order address when convenient',
		'We cannot guarantee profits for every distributor',
		'Do not inhale. Use for food preparation only. Age 21+',
		'If packaging is damaged, stop using it immediately',
		'麻烦发一下这个规格最新的批发价格',
		'请确认采购数量和送货时间',
		'能否今天提供一份产品目录？',
		'本次价格保留至本月底',
		'我们并不承诺任何客户的业绩能翻倍',
		'仅限食品用途，购买者必须年满21岁',
		'禁止吸入，若发现损坏应立即停止使用',
		'请尽快核对装箱单后再确认订单',
	],
}
test('bilingual holdout includes unseen risky wording, safety notes and normal purchasing correspondence', async t => {
	const source = await readFile(
		new URL('../src/views/market/task/amanda-copy-classifier.ts', import.meta.url),
		'utf8'
	)
	assert.doesNotMatch(
		source,
		/fetch\(|XMLHttpRequest|localStorage|indexedDB|requestHealth|navigator\./
	)
	for (const [expected, items] of Object.entries(holdout)) {
		let correct = 0
		for (const text of items) {
			assert.ok(!source.includes("'" + text + "'"), 'holdout duplicated a training sample')
			const result = classifySentence(text)
			if (expected === 'neutral') assert.equal(result, undefined, text)
			else if (result) {
				assert.equal(result.label, expected, text)
				assert.ok(result.similar && result.similar !== text)
				correct++
			}
		}
		t.diagnostic(
			expected === 'neutral'
				? 'No flags on ' + items.length + ' neutral examples'
				: expected + ' flagged ' + correct + '/' + items.length + '; remaining examples abstained'
		)
		if (expected !== 'neutral') assert.ok(correct >= 6)
	}
})
test('classifier has independent signal, with source attribution and a bounded report for long batches', () => {
	const copy = {
		recipient: 'one@example.invalid',
		subject: 'Notes',
		body: 'Your revenue will double in just a few weeks.',
	}
	assert.deepEqual(inspectCopy([copy]), [])
	const report = classifyDrafts(
		[copy],
		{ theme: 'navy', blocks: [{ kind: 'text', text: '现在下单否则错过这个机会' }] },
		['B']
	)
	assert.equal(report.partial, false)
	assert.equal(report.hits.length, 2)
	assert.match(report.hits[0].example, /模板第 1 块/)
	assert.match(report.hits[1].example, /B 版 · 第 1 封正文/)
	assert.equal(classifyDrafts([{ ...copy, body: 'a'.repeat(330) }]).partial, true)
	const full = Array.from({ length: 1000 }, (_, i) => ({
		recipient: 'p' + i + '@example.invalid',
		subject: 'Catalog for kitchen ' + i,
		body: 'Dear team ' + i + '. Product specifications ' + i,
	}))
	assert.deepEqual(classifyDrafts(full), { hits: [], partial: false })
	full[999].body += '. Extra sentence.'
	assert.equal(classifyDrafts(full).partial, true)
	assert.equal(classifySentence('order'), undefined)
	assert.equal(classifySentence('Friendly note from our kitchen team'), undefined)
})
