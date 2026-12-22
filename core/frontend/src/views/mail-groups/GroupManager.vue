<template>
	<n-button :disabled="disabled" @click="open">客户分组</n-button>
	<n-modal
		:show="visible"
		preset="card"
		title="客户分组"
		:style="{ width: 'min(850px, calc(100vw - 24px))' }"
		:closable="!writing"
		:close-on-esc="!writing && !pending"
		:mask-closable="!writing && !pending"
		@update:show="
			value => {
				if (!value) close()
			}
		">
		<div class="group-manager">
			<section v-if="pending" class="confirm-group" aria-label="确认分组操作">
				<h3>{{ pending.title }}</h3>
				<p>{{ pending.detail }}</p>
				<p v-if="markerNotice" class="marker-notice" role="status">{{ markerNotice }}</p>
				<template v-if="'profiles' in pending.input && pending.input.profiles?.length">
					<p>
						同时保存
						{{ pending.input.profiles.length }}
						位客户的姓名或公司。资料只在你的后台保存，已有内容不会被覆盖。
					</p>
					<ul class="members profile-review">
						<li v-for="entry in pending.input.profiles" :key="entry.email">
							<bdi>{{ entry.email }}</bdi>
							<span>{{ entry.contact }}</span> <span>{{ entry.company }}</span>
						</li>
					</ul>
				</template>
				<ul v-if="'recipients' in pending.input" class="members">
					<li v-for="email in pending.input.recipients" :key="email">
						<bdi>{{ email }}</bdi>
					</li>
				</ul>
				<p class="note">只修改分组，不会发信、登记订阅或建立发送任务。</p>
				<n-flex justify="end">
					<n-button :disabled="locked" @click="pending = null">取消</n-button>
					<n-button
						:type="destructive ? 'error' : 'primary'"
						:loading="writing"
						:disabled="locked"
						@click="confirmChange">
						确认{{ pending.title }}
					</n-button>
				</n-flex>
			</section>
			<template v-else>
				<n-flex align="center" justify="space-between">
					<span>共 {{ data.groups.length }} 个分组 · 本次选中 {{ targets.length }} 个邮箱</span>
					<n-button size="small" :disabled="locked" @click="refresh">刷新分组</n-button>
				</n-flex>
				<p v-if="!allowPick && targets.length" class="target-summary">
					<strong>本次分组</strong>
					<bdi v-for="address in targets" :key="address">{{ address }}</bdi>
				</p>
				<p v-else-if="!allowPick" class="note">
					在会话列表勾选客户后点「批量分组」，也可点客户旁的「分组」。
				</p>
				<p v-if="notice" class="note" role="status">{{ notice }}</p>
				<n-alert v-if="error" type="warning" role="alert">{{ error }}</n-alert>
				<div v-if="!error" class="group-grid">
					<section aria-label="分组列表">
						<n-input
							v-model:value="newName"
							:disabled="locked"
							placeholder="新分组名称（1–60 字）"
							:input-props="{ 'aria-label': '新分组名称' }"
							@keydown.enter.prevent="stageName('create')" />
						<n-button
							block
							type="primary"
							:disabled="locked || !validName(newName.trim())"
							@click="stageName('create')"
							>添加分组</n-button
						>
						<p v-if="newName && !validName(newName.trim())" role="alert">
							请输入 1–60 个可见字符。
						</p>
						<ul v-if="data.groups.length" class="groups">
							<li v-for="group in data.groups" :key="group.id">
								<button
									type="button"
									:aria-pressed="active?.id === group.id"
									:disabled="locked"
									@click="choose(group.id)">
									<bdi>{{ group.name }}</bdi
									><span>{{ group.count }} 人</span>
								</button>
							</li>
						</ul>
						<p v-else-if="!busy" class="note">还没有分组。输入名称即可创建空分组。</p>
					</section>
					<section v-if="active" aria-label="分组成员">
						<n-flex align="center" justify="space-between">
							<h3>
								<bdi>{{ active.name }}</bdi> · {{ active.count }} 人
							</h3>
							<n-flex>
								<n-button size="small" :disabled="locked" @click="startRename">改名</n-button>
								<n-button
									size="small"
									type="error"
									secondary
									:disabled="locked"
									@click="stageDelete"
									>删除分组</n-button
								>
							</n-flex>
						</n-flex>
						<template v-if="editing">
							<n-input
								v-model:value="rename"
								:disabled="locked"
								:input-props="{ 'aria-label': '修改分组名称' }"
								placeholder="分组名称（1–60 字）"
								@keydown.enter.prevent="stageName('rename')" />
							<n-flex>
								<n-button :disabled="locked" size="small" @click="editing = false"
									>取消改名</n-button
								>
								<n-button
									size="small"
									:disabled="locked || !validName(rename.trim()) || active.name === rename.trim()"
									@click="stageName('rename')"
									>保存名称</n-button
								>
							</n-flex>
						</template>
						<template v-if="targets.length">
							<p v-if="!incoming" role="alert">请核对当前勾选的邮箱地址，一次最多 1,000 个。</p>
							<template v-else>
								<n-flex>
									<n-button
										secondary
										type="primary"
										:disabled="locked || !adding.length || overCapacity"
										@click="stageMembers('add')">
										{{ allowPick ? '加入当前勾选' : '加入此组' }}（{{ adding.length }}）
									</n-button>
									<n-button
										v-if="supplements.length"
										type="primary"
										secondary
										:disabled="locked"
										@click="stageProfiles"
										>补全客户资料（{{ supplements.length }}）</n-button
									>
									<n-button :disabled="locked || !removing.length" @click="stageMembers('current')">
										{{ allowPick ? '移出当前勾选' : '移出此组' }}（{{ removing.length }}）
									</n-button>
								</n-flex>
								<p v-if="overCapacity" role="alert">加入后超过 1,000 人，请减少勾选数量。</p>
								<p v-else class="note">仅加入尚未在组内的邮箱，移出不删除客户或邮件。</p>
							</template>
						</template>
						<template v-if="active.count">
							<n-input
								v-model:value="search"
								clearable
								:disabled="locked"
								placeholder="搜索邮箱、姓名或公司"
								:input-props="{ 'aria-label': '搜索组内邮箱' }" />
							<n-flex align="center">
								<n-button
									size="small"
									:disabled="locked || !filtered.length"
									@click="selectFiltered"
									>全选当前结果（{{ filtered.length }}）</n-button
								>
								<n-button size="small" :disabled="locked || !selected.length" @click="selected = []"
									>清空选择</n-button
								>
								<span>已选 {{ picked.length }} 人</span>
							</n-flex>
							<div v-if="showDelivery" class="group-history">
								<template v-if="history">
									<label
										>按最近记录筛选
										<select v-model="scope" :disabled="locked">
											<option value="">全部成员</option>
											<option value="unseen">未查到记录</option>
											<option v-for="(label, key) in deliveryFilters" :key="key" :value="key">
												{{ label }}
											</option>
										</select>
									</label>
									<p class="note">受理不保证送达。切换筛选会保留已勾选的客户。</p>
								</template>
								<span v-else role="status">{{ historyNote }}</span>
							</div>
							<n-checkbox-group
								v-model:value="selected"
								class="members"
								:disabled="locked"
								aria-label="勾选组内邮箱">
								<n-checkbox v-for="email in pageRows" :key="email" :value="email"
									><bdi>{{ email }}</bdi>
									<span v-if="byEmail.get(email)" class="profile-label">
										<bdi>{{ byEmail.get(email)?.contact }}</bdi>
										<bdi>{{ byEmail.get(email)?.company }}</bdi>
									</span>
									<small v-if="showDelivery && history" class="profile-label">{{
										historyText(email)
									}}</small>
								</n-checkbox>
							</n-checkbox-group>
							<p v-if="!filtered.length" class="note">未找到匹配的邮箱。</p>
							<n-pagination
								v-if="filtered.length > pageSize"
								v-model:page="page"
								:page-slot="5"
								:page-size="pageSize"
								:item-count="filtered.length"
								:disabled="locked" />
							<n-flex justify="end">
								<n-button :disabled="locked || !picked.length" @click="stageMembers('selected')"
									>移出所选成员</n-button
								>
								<n-button
									v-if="allowPick"
									type="primary"
									:disabled="locked || !picked.length"
									@click="pick"
									>使用所选邮箱（{{ picked.length }}）</n-button
								>
							</n-flex>
							<p v-if="allowPick" class="note">
								使用所选邮箱只会填入收件人，后续仍需你核对名单和确认发送。
							</p>
						</template>
						<p v-else class="note">
							组内暂无成员。{{
								allowPick
									? '先在页面勾选客户，再点「加入当前勾选」。'
									: targets.length
										? '点击「加入此组」添加上方选中的客户。'
										: '请先在列表勾选客户。'
							}}
						</p>
					</section>
					<p v-else-if="busy" role="status">正在读取分组…</p>
					<p v-else class="note">选择分组查看成员。仅打开分组不会提交当前勾选的邮箱。</p>
				</div>
				<n-flex justify="end"><n-button :disabled="writing" @click="close">关闭</n-button></n-flex>
			</template>
		</div>
	</n-modal>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import {
	matchHistory,
	sentLabel,
	deliveryFilters,
	deliveryMatches,
	type HistoryEntry,
	type DeliveryFilter,
} from '../market/task/send-history'
import { useUserStore } from '@/store'
import { NoAccess, requestHealth, ReviewRefused } from '@/views/overview/mail-health'
import {
	checkResult,
	maxMembers,
	uniqueAddresses,
	validName,
	type GroupData,
	type GroupProfile,
	type GroupChange,
	type GroupRequest,
} from './groups'

const props = defineProps<{
	recipients: string[]
	disabled: boolean
	allowPick?: boolean
	showDelivery?: boolean
	contacts?: Record<string, { contact: string; company: string }>
}>()
const emit = defineEmits<{
	pick: [addresses: string[], id: number, profiles: GroupProfile[]]
	changed: [removedFrom: number]
}>()
const user = useUserStore()
const visible = ref(false)
const busy = ref(false)
const writing = ref(false)
const locked = computed(() => props.disabled || busy.value)
const newName = ref('')
const editing = ref(false)
const rename = ref('')
const notice = ref('')
const error = ref('')
const blank = (): GroupData => ({ groups: [], group_id: 0, recipients: [] })
const data = shallowRef<GroupData>(blank())
const pending = shallowRef<{ input: GroupChange; title: string; detail: string } | null>(null)
const destructive = computed(
	() => pending.value?.input.action === 'delete' || pending.value?.input.action === 'remove'
)
const active = computed(() => data.value.groups.find(g => g.id === data.value.group_id))
// Match the exact group names used by amanda_company_index.go, not similar custom labels.
function marksCompany(name: string) {
	return ['官网询盘', '已报价', '已成交', '老客户'].includes(name) || /^负责人 · .+/u.test(name)
}
const markerNotice = computed(() => {
	const change = pending.value?.input
	if (
		!change ||
		change.action === 'add' ||
		change.action === 'remove' ||
		change.action === 'profiles'
	)
		return ''
	const before = change.action === 'create' ? '' : (active.value?.name ?? '')
	const after = 'name' in change ? change.name : ''
	const removed = marksCompany(before) ? '本组将不再标记「' + before + '」。' : ''
	const added = marksCompany(after) ? '本组将用于标记「' + after + '」。' : ''
	if (!removed && !added) return ''
	return '「公司往来」会按组名给已关联的公司加标记。' + removed + added
})
const single = ref('')
const targets = computed(() => (single.value ? [single.value] : props.recipients))
const incoming = computed(() => uniqueAddresses(targets.value))
const differences = computed(() => {
	const current = new Set(data.value.recipients.map(email => email.toLowerCase()))
	const desired = new Set(incoming.value?.map(email => email.toLowerCase()) ?? [])
	return {
		add: (incoming.value ?? []).filter(email => !current.has(email.toLowerCase())),
		remove: data.value.recipients.filter(email => desired.has(email.toLowerCase())),
	}
})
const adding = computed(() => differences.value.add)
const removing = computed(() => differences.value.remove)
const byEmail = computed(() => new Map(data.value.profiles?.map(row => [row.email, row])))
function missingFields(addresses: string[]): GroupProfile[] {
	if (!props.allowPick || !props.contacts) return []
	const result: GroupProfile[] = []
	for (const email of addresses) {
		const next = props.contacts[email.toLowerCase()]
		if (!next) continue
		const prior = byEmail.value.get(email)
		const company = prior?.company ? '' : next.company
		const contact = prior?.contact ? '' : next.contact
		if (company || contact) result.push({ email, company, contact })
	}
	return result
}
const supplements = computed(() => missingFields(removing.value))
function stageProfiles() {
	const group = active.value
	if (!visible.value || !group || locked.value || pending.value || !supplements.value.length) return
	pending.value = {
		title: '补全客户资料',
		detail: '按邮箱补全「' + group.name + '」中缺少的字段，不增删组员。',
		input: {
			action: 'profiles',
			group_id: group.id,
			version: group.version,
			confirmed: true,
			profiles: supplements.value,
		},
	}
}
const overCapacity = computed(() => data.value.recipients.length + adding.value.length > maxMembers)
const search = ref('')
const selected = ref<string[]>([])
const page = ref(1)
const pageSize = 25
const scope = ref<DeliveryFilter | 'unseen' | ''>('')
const history = shallowRef<Map<string, HistoryEntry>>()
const historyNote = ref('')
watch(
	data,
	async (group, _, onCleanup) => {
		scope.value = ''
		history.value = undefined
		if (!props.showDelivery || !visible.value || !group.recipients.length) return
		const task = new AbortController()
		onCleanup(() => task.abort())
		historyNote.value = '正在核对退信…'
		const timeout = window.setTimeout(() => task.abort(), 20000)
		try {
			const result = await requestHealth('amanda_send_index', {}, user.login.token, task.signal)
			const matches = await matchHistory(
				result,
				group.recipients.map(email => email.toLowerCase()),
				task.signal
			)
			if (!task.signal.aborted && data.value === group) history.value = matches.sent
		} catch {
			if (data.value === group) historyNote.value = '暂时无法核对，选取后请在列表里重新核对。'
		} finally {
			window.clearTimeout(timeout)
		}
	},
	{ flush: 'sync' }
)
function historyText(email: string) {
	const entry = history.value?.get(email.toLowerCase())
	if (!entry) return '未查到发送记录'
	return sentLabel(entry.sent_at, entry.pending, entry)
}
const filtered = computed(() => {
	const query = search.value.trim().toLowerCase()
	return data.value.recipients.filter(email => {
		const entry = history.value?.get(email.toLowerCase())
		if (scope.value && (scope.value === 'unseen' ? !!entry : !deliveryMatches(entry, scope.value)))
			return false
		const profile = byEmail.value.get(email)
		return [email, profile?.contact, profile?.company].some(v => v?.toLowerCase().includes(query))
	})
})
const pageRows = computed(() =>
	filtered.value.slice((page.value - 1) * pageSize, page.value * pageSize)
)
const picked = computed(() => {
	const keys = new Set(selected.value)
	return data.value.recipients.filter(email => keys.has(email))
})
let controller: AbortController | null = null
function resetSelection() {
	pending.value = null
	selected.value = []
	page.value = 1
	search.value = ''
	editing.value = false
	rename.value = ''
}
function clear() {
	controller?.abort()
	controller = null
	busy.value = false
	writing.value = false
	visible.value = false
	single.value = ''
	data.value = blank()
	newName.value = notice.value = error.value = ''
	resetSelection()
}
function close() {
	if (!writing.value) clear()
}
watch([scope, search], () => {
	page.value = 1
})
watch(() => [user.login.token, user.isLogin], clear, { flush: 'sync' })
// A saved edit can invalidate a review and trigger a short status refresh.
// Block further actions during that refresh, but keep the updated group in view.
watch(
	() => props.disabled,
	disabled => {
		if (disabled && (busy.value || pending.value)) clear()
	},
	{ flush: 'sync' }
)
watch(
	() => JSON.stringify([targets.value, props.contacts]),
	() => {
		if (
			pending.value &&
			!writing.value &&
			('recipients' in pending.value.input || 'profiles' in pending.value.input)
		) {
			pending.value = null
			notice.value = '当前勾选已变化，请重新核对操作。'
		}
	},
	{ flush: 'sync' }
)
onBeforeUnmount(clear)

async function request(input: GroupRequest) {
	if (!visible.value || locked.value) return
	const task = new AbortController()
	controller = task
	const change = 'confirmed' in input
	const timer = window.setTimeout(() => task.abort(), 20000)
	busy.value = true
	writing.value = change
	error.value = notice.value = ''
	try {
		if (!user.isLogin || !user.login.token) throw new NoAccess()
		const result = await requestHealth('amanda_groups', input, user.login.token, task.signal)
		task.signal.throwIfAborted()
		if (controller !== task) return
		data.value = checkResult(result, input, data.value)
		resetSelection()
		if (change) {
			if (input.action === 'create') newName.value = ''
			notice.value = '分组已更新。'
			emit('changed', input.action === 'delete' || input.action === 'remove' ? input.group_id : 0)
		}
	} catch (cause) {
		if (controller !== task) return
		data.value = blank()
		resetSelection()
		error.value =
			cause instanceof NoAccess
				? '请使用有权限的账号登录后再试。'
				: cause instanceof ReviewRefused && cause.message
					? cause.message
					: change
						? '修改结果未确认。请刷新分组核对结果，避免重复操作。'
						: '暂时无法读取分组，请刷新分组。'
	} finally {
		window.clearTimeout(timer)
		if (controller === task) {
			controller = null
			busy.value = writing.value = false
		}
	}
}
function open() {
	if (visible.value || locked.value) return
	visible.value = true
	return refresh()
}
function openFor(address: string) {
	if (visible.value || locked.value || props.allowPick || !uniqueAddresses([address])) return
	single.value = address
	return open()
}
function openGroup(id: number) {
	if (visible.value || locked.value || !Number.isSafeInteger(id) || id <= 0) return
	visible.value = true
	return request({ action: 'members', group_id: id })
}
defineExpose({ open, openFor, openGroup })
function refresh() {
	if (!pending.value) return request({ action: 'list' })
}
function choose(id: number) {
	if (!pending.value && data.value.groups.some(group => group.id === id))
		return request({ action: 'members', group_id: id })
}
function selectFiltered() {
	if (!locked.value && !pending.value)
		selected.value = [...new Set([...selected.value, ...filtered.value])]
}
function pick() {
	if (
		!visible.value ||
		locked.value ||
		!props.allowPick ||
		pending.value ||
		!active.value ||
		!picked.value.length
	)
		return
	const addresses = [...picked.value]
	const id = active.value.id
	const profiles = addresses.flatMap(email => byEmail.value.get(email) ?? [])
	clear()
	emit('pick', addresses, id, profiles)
}
function startRename() {
	if (!active.value || locked.value) return
	editing.value = true
	rename.value = active.value.name
}
function stageName(action: 'create' | 'rename') {
	if (!visible.value || locked.value || pending.value || error.value) return
	const name = (action === 'create' ? newName.value : rename.value).trim()
	if (!validName(name)) return
	const group = active.value
	if (action === 'create') {
		pending.value = {
			input: { action, name, confirmed: true },
			title: '添加分组',
			detail: '创建空分组「' + name + '」。创建后可继续将选中的客户加入该组。',
		}
	} else if (group && name !== group.name) {
		pending.value = {
			input: { action, name, group_id: group.id, version: group.version, confirmed: true },
			title: '改名',
			detail: '将「' + group.name + '」改为「' + name + '」。组内成员和邮件记录保持不变。',
		}
	}
}
function stageDelete() {
	const group = active.value
	if (!visible.value || locked.value || pending.value || !group) return
	pending.value = {
		input: { action: 'delete', group_id: group.id, version: group.version, confirmed: true },
		title: '删除分组',
		detail:
			'删除「' +
			group.name +
			'」及组内 ' +
			group.count +
			' 条成员关联。不会删除客户、邮件或其他分组。',
	}
}
function stageMembers(source: 'add' | 'current' | 'selected') {
	const group = active.value
	if (
		!visible.value ||
		locked.value ||
		pending.value ||
		!group ||
		(source === 'add' && overCapacity.value)
	)
		return
	const addingMembers = source === 'add'
	const recipients = addingMembers
		? adding.value
		: source === 'current'
			? removing.value
			: picked.value
	if (!recipients.length) return
	const profiles = addingMembers ? missingFields(recipients) : []
	pending.value = {
		input: {
			...(addingMembers
				? { action: 'add' as const, ...(profiles.length ? { profiles } : {}) }
				: { action: 'remove' as const }),
			group_id: group.id,
			version: group.version,
			recipients: [...recipients],
			confirmed: true,
		},
		title: addingMembers ? '加入分组' : '移出分组',
		detail:
			'将以下 ' +
			recipients.length +
			' 个邮箱' +
			(addingMembers ? '加入' : '移出') +
			'「' +
			group.name +
			'」。',
	}
}
function confirmChange() {
	if (pending.value) return request(pending.value.input)
}
</script>

<style scoped>
.group-history select {
	color: inherit;
	background: var(--color-bg-2);
	border: 1px solid var(--color-border-1);
	padding: 6px;
	border-radius: 6px;
	font-size: 16px;
	min-height: 40px;
	max-width: 100%;
}
.profile-label,
.profile-review li {
	display: grid;
	gap: 2px;
	overflow-wrap: anywhere;
}
.profile-label bdi:empty {
	display: none;
}
.profile-label bdi:first-child {
	font-weight: 600;
}
.profile-label bdi:last-child {
	font-size: 13px;
	color: var(--color-text-2);
}

.group-manager {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 14px;
	max-height: 72vh;
	overflow-y: auto;
	overflow-wrap: anywhere;
}
.target-summary {
	display: flex;
	flex-wrap: wrap;
	gap: 4px 12px;
	background: var(--color-primary-2);
	border-radius: 6px;
	padding: 8px 12px;
	max-height: 112px;
	overflow: auto;
}
.group-manager :is(h3, p, ul) {
	margin: 0;
}
.group-manager h3 {
	font-size: 16px;
	min-width: 0;
}
.group-manager .note {
	opacity: 0.78;
	font-size: 13px;
}
.marker-notice {
	background: var(--color-primary-2);
	padding: 10px 12px;
	border-radius: 6px;
}
.group-grid {
	display: grid;
	grid-template-columns: minmax(190px, 30%) minmax(0, 1fr);
	gap: 20px;
}
.group-manager section {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	align-content: start;
	gap: 10px;
}
.groups,
.members {
	overflow-y: auto;
	padding: 0;
	list-style: none;
	max-height: 34vh;
}
.groups button {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 8px;
	width: 100%;
	min-height: 42px;
	padding: 8px 10px;
	border: 0;
	border-radius: 5px;
	text-align: left;
	color: inherit;
	background: none;
	cursor: pointer;
}
.groups button span {
	white-space: nowrap;
}
.groups button:disabled {
	opacity: 0.6;
	cursor: default;
}
.groups button:hover {
	background: rgba(126, 134, 145, 0.09);
}
.groups button[aria-pressed='true'] {
	background: rgba(21, 161, 105, 0.12);
	font-weight: 600;
}
.members li,
.members :deep(.n-checkbox) {
	display: flex;
	padding: 7px 2px;
	overflow-wrap: anywhere;
}
.members :deep(.n-checkbox__label) {
	min-width: 0;
}
.group-manager :deep(.n-pagination) {
	max-width: 100%;
	overflow-x: auto;
}
@media (max-width: 660px) {
	.group-grid {
		grid-template-columns: minmax(0, 1fr);
		gap: 16px;
	}
	.groups {
		max-height: 18vh;
	}
}
</style>
