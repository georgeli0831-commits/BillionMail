import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import * as vue from 'vue'
import { parse, compileScript } from 'vue/compiler-sfc'
import * as experiment from '../src/views/market/task/amanda-experiment.ts'
import * as classifier from '../src/views/market/task/amanda-copy-classifier.ts'
import { componentAt } from './local-ai-fixtures.mjs'

const { assignVersions, buildExperiment, inspectCopy, versionNames } = experiment
const noShuffle = () => 0.99999
const copy = i => ({
	recipient: 'p' + i + '@example.invalid',
	subject: 'Menu for cafe ' + i,
	body: 'Hello,\n\nOur foodservice catalog.',
})
const base = Array.from({ length: 7 }, (_, i) => copy(i))
const personFor = address =>
	({
		'p1@example.invalid': { contact: 'Tori', company: 'North Kitchen' },
		'p2@example.invalid': { contact: '', company: 'Pine Coffee' },
	})[address]
const B = { subject: 'Catalog for 【联系人】', body: '' }
const C = { subject: '', body: 'Dear {{contact}},\r\n\r\nFor 【公司】.' }
const D = {
	subject: 'Specifications for {{contact}}',
	body: 'Dear 【联系人】,\n\nThe new menu for {{company}}.',
}

test('2–4 variants distribute all seats evenly and rerolls differ even when RNG repeats', () => {
	for (let n = 2; n <= 4; n++) {
		for (const size of [n, n + 1, 11, 700, 1000]) {
			const labels = assignVersions(size, n, undefined, noShuffle)
			assert.equal(labels.length, size)
			const counts = versionNames.slice(0, n).map(name => labels.filter(l => l === name).length)
			assert.ok(counts.every(c => c > 0))
			assert.ok(Math.max(...counts) - Math.min(...counts) <= 1)
			assert.notDeepEqual(assignVersions(size, n, labels, noShuffle), labels)
		}
	}
	for (const args of [
		[1, 2],
		[3, 4],
		[3, 1],
		[10, 5],
		[2.1, 2],
		[1001, 2],
	])
		assert.throws(() => assignVersions(...args))
})

test('rendered A stays unchanged, other versions reuse names, company fallback, greetings and omitted fields', () => {
	const before = structuredClone(base)
	const plan = buildExperiment(base, [B, C, D], personFor, undefined, noShuffle)
	assert.deepEqual(plan.variants, ['A', 'B', 'C', 'D', 'A', 'B', 'C'])
	assert.deepEqual(
		plan.copies.map(c => c.recipient),
		base.map(c => c.recipient)
	)
	assert.deepEqual(plan.copies[0], base[0])
	assert.equal(plan.copies[1].subject, 'Catalog for Tori')
	assert.equal(plan.copies[1].body, base[1].body)
	assert.equal(plan.copies[2].subject, base[2].subject)
	assert.equal(plan.copies[2].body, 'Dear Pine Coffee,\n\nFor Pine Coffee.')
	assert.equal(plan.copies[3].subject, 'Specifications for your team')
	assert.equal(plan.copies[3].body, 'Hello,\n\nThe new menu for your team.')
	assert.deepEqual(base, before)
})

test('reject duplicate addresses, empty or identical versions, invalid tokens, unsafe headers and oversized bodies', () => {
	const build = (base, alts) => buildExperiment(base, alts, personFor, undefined, noShuffle)
	assert.throws(() =>
		build([copy(1), { ...copy(1), recipient: copy(1).recipient.toUpperCase() }], [B])
	)
	for (const draft of [
		{ subject: '', body: '' },
		{ subject: 'x\ny', body: '' },
		{ subject: 'x'.repeat(161), body: '' },
		{ subject: 'x', body: '文'.repeat(11000) },
		{ subject: '{{wrong}}', body: '' },
	]) {
		assert.throws(() => build(base, [draft]))
	}
	assert.throws(() => build(base, [B, { ...B }]))
	assert.throws(() => build([copy(0), copy(1)], [{ subject: copy(1).subject, body: '' }]))
})

test('local checks cover rendered versions, shared template text and actual safety footer without treating normal warnings as promotion', () => {
	const footer =
		'Food-grade N2O · For culinary use only · 21+\nDo not inhale.\nTo stop receiving these emails, reply "unsubscribe".'
	assert.deepEqual(inspectCopy([{ ...copy(1), body: footer }], undefined, footer), [])
	assert.deepEqual(
		inspectCopy([{ ...copy(1), body: '12+ flavors and 10+ years of experience' }]),
		[]
	)
	assert.equal(inspectCopy([{ ...copy(1), body: 'For customers 18+' }])[0].category, '年龄')
	const sample = {
		...copy(0),
		subject: 'Re: ACT NOW!!!',
		body: 'Dear there,\nFor all ages. Guaranteed delivery. FDA approved.',
	}
	const findings = inspectCopy(
		[copy(1), sample],
		{ theme: 'navy', blocks: [{ kind: 'heading', text: 'Recreational use' }] },
		'For culinary use only',
		['A', 'B']
	)
	assert.deepEqual(
		findings.map(f => f.category).sort(),
		['促销', '占位', '年龄', '承诺', '资质', '标题', '用途', '页脚'].sort()
	)
	assert.match(findings.find(f => f.category === '年龄').example, /B 版 · 第 2 封/)
	assert.match(findings.find(f => f.category === '用途').example, /模板第 1 块/)
	assert.match(findings.find(f => f.category === '页脚').example, /21\+、禁吸入、退订/)
})

test('actual Vue component compiles; no lost manual edits or stale assignment', async () => {
	const path = 'market/task/components/AmandaExperiment.vue'
	const source = await readFile(new URL('../src/views/' + path, import.meta.url), 'utf8')
	const { descriptor, errors } = parse(source, { filename: path })
	assert.deepEqual(errors, [])
	compileScript(descriptor, { id: 'experiment', inlineTemplate: true })
	assert.doesNotMatch(source, /fetch\(|requestHealth|localStorage|dispatchAmanda/)
	const props = vue.reactive({
		copies: structuredClone(base),
		personFor,
		disabled: false,
		hasEdits: false,
	})
	let pending = false
	const vm = await componentAt(
		path,
		props,
		{ '../amanda-experiment': experiment, '../amanda-copy-classifier': classifier },
		{},
		{
			expose() {},
			emit(name, value) {
				if (name === 'pending') pending = value
				else if (name === 'update:modelValue') props.modelValue = value
				else assert.fail(name)
			},
		}
	)
	props.hasEdits = true
	vm.edit()
	assert.equal(pending, false)
	props.hasEdits = false
	await vue.nextTick()
	vm.edit()
	assert.equal(pending, true)
	vm.assign()
	assert.equal(pending, true)
	assert.equal(props.modelValue, undefined)
	vm.drafts.value[0] = { ...B }
	vm.assign()
	assert.equal(pending, false)
	const first = props.modelValue.variants
	vm.assign()
	assert.notDeepEqual(props.modelValue.variants, first)
	props.copies[0].subject = 'User correction'
	await vue.nextTick()
	assert.equal(props.modelValue, undefined)
	assert.equal(props.copies[0].subject, 'User correction')
	vm.edit()
	vm.assign()
	assert.ok(props.modelValue)
	props.copies.pop()
	await vue.nextTick()
	assert.equal(props.modelValue, undefined)
	assert.equal(vm.drafts.value[0].subject, '')
	assert.equal(pending, false)
})
