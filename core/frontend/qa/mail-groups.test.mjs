import test from 'node:test'
import assert from 'node:assert/strict'
import * as vue from 'vue'
import * as histories from '../src/views/market/task/send-history.ts'
import * as groups from '../src/views/mail-groups/groups.ts'
import { componentAt, moduleAt } from './local-ai-fixtures.mjs'

const health = await moduleAt('overview/mail-health.ts', {})
const a = 'A@example.invalid'
const b = 'b@example.invalid'
const c = 'c@example.invalid'
const empty = () => ({ groups: [], group_id: 0, recipients: [] })
function data(recipients = [a, b], version = 1, name = '展会', id = 17) {
	return { group_id: id, groups: [{ id, name, version, count: recipients.length }], recipients }
}
const list = (...items) => ({ ...empty(), groups: items.flatMap(item => item.groups) })
const plain = x => JSON.parse(JSON.stringify(x))

test('shared shortcuts keep order, reject stale saves and missing, duplicate or excess groups', () => {
	const all = Array.from({length: 9}, (_, i) => data([], 1, '客户' + i, i + 1))
	const result = { ...list(...all), pin_ids: [2, 1], pin_version: 3 }
	assert.deepEqual(groups.readShortcuts(result, { pin_ids: [2, 1], pin_version: 2 }).pin_ids, [2, 1])
	for (const pin_ids of [[1, 1], [10], [1,2,3,4,5,6,7,8,9]]) {
		assert.throws(() => groups.readShortcuts({...result, pin_ids}))
	}
	assert.throws(() => groups.readShortcuts(result, {pin_ids: [2, 1], pin_version: 3}))
	assert.throws(() => groups.readShortcuts(result, {pin_ids: [1, 2], pin_version: 2}))
})

async function setup(handler, overrides = {}) {
	const props = vue.reactive({ recipients: [a, b], disabled: false, allowPick: true, ...overrides })
	const user = vue.reactive({ isLogin: true, login: { token: 'fixture' } })
	const calls = [],
		events = []
	let unmount
	const page = await componentAt(
		'mail-groups/GroupManager.vue',
		props,
		{
			vue: {
				...vue,
				onBeforeUnmount: fn => {
					unmount = fn
				},
			},
			'@/store': { useUserStore: () => user },
			'@/views/overview/mail-health': {
				...health,
				requestHealth: async (action, input, token, signal) => {
					assert.equal(action, 'amanda_groups')
					assert.equal(token, 'fixture')
					assert.equal(signal.aborted, false)
					calls.push(plain(input))
					return handler(input, signal)
				},
			},
			'./groups': groups,
			'../market/task/send-history': histories,
		},
		{ window: { setTimeout, clearTimeout }, AbortController },
		{
			expose() {},
			emit(name, value) {
				events.push([name, value === undefined ? null : plain(value)])
			},
		}
	)
	return { page, calls, events, props, user, unmount }
}

test('company marker notices reflect exact group names before any change is submitted', async () => {
	for (const name of ['官网询盘', '已报价', '已成交', '老客户', '负责人 · Demo']) {
		const { page, calls } = await setup(() => data([a], 1, name))
		await page.openGroup(17)
		page.newName.value = '负责人 · Test'
		page.stageName('create')
		assert.ok(page.markerNotice.value.includes('本组将用于标记「负责人 · Test」'))
		assert.ok(!page.markerNotice.value.includes(name))
		page.pending.value = null
		page.startRename()
		page.rename.value = '负责人 · Test'
		page.stageName('rename')
		assert.ok(page.markerNotice.value.includes('本组将不再标记「' + name + '」'))
		assert.ok(page.markerNotice.value.includes('本组将用于标记「负责人 · Test」'))
		page.pending.value = null
		page.stageDelete()
		assert.ok(page.markerNotice.value.includes('本组将不再标记「' + name + '」'))
		assert.ok(!page.markerNotice.value.includes('负责人 · Test'))
		assert.equal(calls.length, 1)
	}
	const { page } = await setup(() => data([a], 1, '网站询盘'))
	await page.openGroup(17)
	for (const name of ['已报价客户', '客户负责人 · Demo', '负责人·Demo', '负责人 ·']) {
		page.startRename()
		page.rename.value = name
		page.stageName('rename')
		assert.equal(page.markerNotice.value, '')
		page.pending.value = null
	}
})

test('row action isolates the intended address from unrelated checkbox changes until close', async () => {
	const { page, props, calls } = await setup(
		input => (input.action === 'list' ? list(data()) : data()),
		{ allowPick: false, recipients: [a] }
	)
	await page.openFor(c)
	await page.choose(17)
	page.stageMembers('add')
	props.recipients = [b]
	assert.equal(page.pending.value.input.recipients.join(), c)
	assert.deepEqual(calls, [{ action: 'list' }, { action: 'members', group_id: 17 }])
	page.close()
	assert.equal(page.targets.value.join(), b)
	await page.open()
	await page.choose(17)
	page.stageMembers('current')
	assert.equal(page.pending.value.input.recipients.join(), b)
	page.close()
	props.disabled = true
	await page.openFor(a)
	assert.equal(page.visible.value, false)
})

test('group parser accepts precise IDs, Unicode labels and 1000 addresses, rejects malformed group data', () => {
	assert.deepEqual(groups.readGroups(empty()), empty())
	const full = data(
		Array.from({ length: 1000 }, (_, i) => 'sales' + i + '@example.invalid'),
		12,
		'展'.repeat(60)
	)
	assert.deepEqual(groups.readGroups(full), full)
	const valid = data()
	const bad = [
		null,
		[valid],
		{ ...valid, group_id: 0 },
		{ ...valid, group_id: 100 },
		{ ...valid, groups: [...valid.groups, ...valid.groups] },
		{ ...valid, recipients: [a] },
		data([a, a.toLowerCase()]),
		data(['a@example.invalid,b@example.invalid']),
		data([a + '\n']),
		data(['=test@example.invalid']),
		data([...full.recipients, c]),
		data([a], 0),
		data([a], 1, '展'.repeat(61)),
		data([a], 1, ' '),
		data([a], 1, 't\u202er'),
		data([b], 1, 'test', Number.MAX_SAFE_INTEGER + 1),
		{ ...empty(), recipients: 'bad' },
	]
	for (const value of bad) assert.throws(() => groups.readGroups(value))
})

test('opening and creating a group do not upload current selections; each confirmed change binds the current revision', async () => {
	const answers = [
		empty(),
		data([]),
		data([a, b], 2),
		data([a, b], 3, '官网'),
		data([b], 4, '官网'),
		data([], 5, '官网'),
		empty(),
	]
	const { page, calls, events, props } = await setup(() => answers.shift(), {
		recipients: [a, a.toLowerCase(), b],
	})
	assert.equal(calls.length, 0)
	await page.open()
	page.newName.value = ' 新客户 '.repeat(20)
	page.stageName('create')
	assert.equal(page.pending.value, null)
	page.newName.value = ' 展会 '
	page.stageName('create')
	assert.deepEqual(calls, [{ action: 'list' }])
	await page.confirmChange()
	assert.deepEqual(calls.at(-1), { action: 'create', name: '展会', confirmed: true })
	assert.equal(page.active.value.count, 0)
	page.stageMembers('add')
	assert.equal(calls.length, 2)
	await Promise.all([page.confirmChange(), page.confirmChange()])
	assert.deepEqual(calls.at(-1), {
		action: 'add',
		group_id: 17,
		version: 1,
		confirmed: true,
		recipients: [a, b],
	})
	assert.equal(page.adding.value.length, 0)
	page.rename.value = '官网'
	page.stageName('rename')
	await page.confirmChange()
	assert.deepEqual(calls.at(-1), {
		action: 'rename',
		group_id: 17,
		version: 2,
		name: '官网',
		confirmed: true,
	})
	props.recipients = [a.toLowerCase(), c]
	page.stageMembers('current')
	await page.confirmChange()
	assert.deepEqual(calls.at(-1), {
		action: 'remove',
		group_id: 17,
		version: 3,
		confirmed: true,
		recipients: [a],
	})
	page.selected.value = [b, 'not-in-group@example.invalid']
	page.stageMembers('selected')
	await page.confirmChange()
	assert.deepEqual(calls.at(-1), {
		action: 'remove',
		group_id: 17,
		version: 4,
		confirmed: true,
		recipients: [b],
	})
	page.stageDelete()
	assert.equal(calls.length, 6)
	assert.match(page.pending.value.detail, /不会删除客户/)
	await page.confirmChange()
	assert.deepEqual(calls.at(-1), { action: 'delete', group_id: 17, version: 5, confirmed: true })
	assert.equal(page.active.value, undefined)
	assert.equal(calls.length, 7)
	assert.deepEqual(
		events,
		[0, 0, 0, 17, 17, 17].map(id => ['changed', id])
	)
})

test('search, filtered select-all and picking are local, filtered picks preserve returned order', async () => {
	const current = data([a, b, c])
	const { page, calls, events } = await setup(input =>
		input.action === 'list' ? list(current) : current
	)
	await page.open()
	await page.choose(17)
	page.search.value = 'c@'
	page.selectFiltered()
	page.search.value = 'A@'
	page.selectFiltered()
	assert.equal(page.picked.value.length, 2)
	page.pick()
	assert.deepEqual(events, [['pick', [a, c]]])
	assert.equal(page.visible.value, false)
	assert.deepEqual(calls, [{ action: 'list' }, { action: 'members', group_id: 17 }])
})

test('reply view cannot pick or change a stale selection and never silently trims a full group', async () => {
	const current = data(Array.from({ length: 1000 }, (_, i) => 'sales' + i + '@example.invalid'))
	const { page, props, calls, events } = await setup(
		input => (input.action === 'list' ? list(current) : current),
		{ allowPick: false, recipients: [a] }
	)
	await page.open()
	await page.choose(17)
	page.selectFiltered()
	assert.equal(page.picked.value.length, 1000)
	assert.equal(page.pageRows.value.length, 25)
	page.pick()
	page.stageMembers('add')
	assert.equal(page.pending.value, null)
	props.recipients = [current.recipients[2]]
	page.stageMembers('current')
	assert.ok(page.pending.value)
	props.recipients = [...props.recipients]
	assert.ok(page.pending.value)
	props.recipients.splice(0, 1, b)
	assert.equal(page.pending.value, null)
	await page.confirmChange()
	assert.equal(calls.length, 2)
	assert.deepEqual(events, [])
})

test('lost or inconsistent acknowledgements leave no usable snapshot and never retry automatically', async () => {
	for (const response of [
		null,
		data([a, b], 1),
		data([a], 2),
		data([b, c], 2),
		data([a, b], 2, '展会', 18),
	]) {
		const current = data([a])
		const { page, calls, events } = await setup(input => {
			if (input.action === 'list') return list(current)
			if (input.action === 'members') return current
			if (!response) throw new Error('lost')
			return response
		})
		await page.open()
		await page.choose(17)
		page.stageMembers('add')
		await page.confirmChange()
		assert.match(page.error.value, /未确认/)
		assert.equal(page.active.value, undefined)
		await page.confirmChange()
		assert.equal(calls.length, 3)
		assert.deepEqual(events, [])
	}
})

test('session switch, close, disable and unmount discard pending responses', async () => {
	for (const action of ['close', 'logout', 'disable', 'unmount']) {
		let resolve, requestSignal
		const { page, props, user, unmount } = await setup(
			(_, signal) =>
				new Promise(r => {
					resolve = r
					requestSignal = signal
				})
		)
		const reading = page.open()
		if (action === 'close') page.close()
		if (action === 'logout') user.login.token = ''
		if (action === 'disable') props.disabled = true
		if (action === 'unmount') unmount()
		assert.ok(requestSignal.aborted)
		resolve(list(data()))
		await reading
		assert.equal(page.visible.value, false)
		assert.equal(page.data.value.groups.length, 0)
	}
})

test('customer details can only be attached to an exact, unique member and searchable by name', async () => {
 const profiles=[{email:a,contact:'Nina',company:'Example Market'}]
 const server={...data(),profiles}
 const {page}=await setup(()=>server)
 await page.openGroup(17)
 page.search.value='MARKET'
 assert.deepEqual(plain(page.filtered.value),[a])
 page.search.value='Nina'
 assert.deepEqual(plain(page.filtered.value),[a])
 assert.deepEqual(plain(groups.readGroups(server).profiles),profiles)
 for(const bad of [[{...profiles[0],email:c}], profiles.concat(profiles), [{...profiles[0],company:'=formula'}], [{...profiles[0],contact:'Name\nFrom'}], [{...profiles[0],contact:'',company:''}]]){
 assert.throws(()=>groups.readGroups({...server,profiles:bad}))
 }
})
test('profile completion modifies missing fields only after confirmation and checks the response',async()=>{
 const profiles=[{email:a,contact:'Lee',company:'Test Co'}]
 const first={...data(),profiles:[{...profiles[0],contact:''}]}
 const second={...data([a,b],2),profiles}
 const {page,calls}=await setup(input=>input.action==='members'?first:second,{contacts:{[a.toLowerCase()]:{company:'Test Co',contact:'Lee'}}})
 await page.openGroup(17)
 page.stageProfiles()
 assert.equal(calls.length,1)
 const proposal=plain(page.pending.value.input)
 assert.deepEqual(proposal,{action:'profiles',group_id:17,version:1,profiles:[{email:a,company:'',contact:'Lee'}],confirmed:true})
 assert.throws(()=>groups.checkResult(data([a,b],2),proposal,first))
 await page.confirmChange()
 assert.deepEqual(calls[1],proposal)
 assert.equal(page.supplements.value.length,0)
 assert.deepEqual(plain(page.data.value.profiles),profiles)
})
test('only new selected group members carry their contact fields', async()=>{
 const {page}=await setup(()=>data([b]),{contacts:{[a.toLowerCase()]:{contact:'Zoe',company:'Kitchen'},[b]:{contact:'Existing',company:'Do not send'},[c]:{contact:'Other',company:'Not selected'}}})
 await page.openGroup(17)
 page.stageMembers('add')
 assert.deepEqual(plain(page.pending.value.input.profiles),[{email:a,contact:'Zoe',company:'Kitchen'}])
})
