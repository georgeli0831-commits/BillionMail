<template>
	<n-button size="small" :disabled="disabled" @click="show()"> 定时发送记录 </n-button>
	<n-modal
		v-model:show="open"
		preset="card"
		title="定时发送"
		:closable="!busy"
		:mask-closable="!busy"
		:close-on-esc="!busy"
		:style="{ width: 'min(620px, calc(100vw - 24px))' }">
		<section class="schedules" aria-label="定时发送记录">
			<div class="line">
				<span>时间按北京时间显示</span>
				<n-button size="small" :disabled="busy" @click="load()">刷新记录</n-button>
			</div>
			<p v-if="note" role="status">{{ note }}</p>
			<p v-if="busy" role="status">正在更新…</p>
			<p v-if="!busy && items?.length === 0">
				还没有定时邮件。选好收件人，在写信页选择「定时发送」，核对后确认。
			</p>
			<article v-for="item in items" :key="item.id">
				<div class="line">
					<strong>#{{ item.id }} · {{ states[item.state] }}</strong>
					<n-button
						v-if="item.state === 'pending' && cancelId !== item.id"
						:disabled="busy"
						size="small"
						@click="cancelId = item.id"
						>取消定时</n-button
					>
				</div>
				<p dir="auto">{{ showFields(item.subject) }}</p>
				<p v-if="item.channel === 'directmail'">DirectMail · 订阅客户</p>
				<p v-if="item.stop_at">截止于 {{ inZone(item.stop_at, beijing) }}</p>
				<div class="muted">
					{{ inZone(item.send_at, beijing) }} · 共 {{ item.total }} 封，已受理
					{{ item.accepted }} 封
					<span v-if="item.state === 'completed' && item.accepted < item.total">
						· 已跳过 {{ item.total - item.accepted }} 封
					</span>
				</div>
				<p v-if="item.reason">{{ item.reason }}</p>
				<template v-if="cancelId === item.id && item.state === 'pending'">
					<p>确定取消这一批的定时发送吗？已保存的草稿仍会保留。</p>
					<n-flex>
						<n-button size="small" :disabled="busy" @click="cancelId = 0">保留定时</n-button>
						<n-button size="small" type="warning" :disabled="busy" @click="load(item.id)"
							>确认取消定时</n-button
						>
					</n-flex>
				</template>
			</article>
		</section>
	</n-modal>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useUserStore } from '@/store'
import { showFields } from '../merge-copy'
import { requestHealth } from '@/views/overview/mail-health'
import { beijing, inZone, readSchedules, states, type ScheduledItem } from '../amanda-schedule'
const props = defineProps<{ disabled: boolean }>()
const user = useUserStore()
const open = ref(false)
const busy = ref(false)
const cancelId = ref(0)
const items = ref<ScheduledItem[]>()
const note = ref('')
let task: AbortController | undefined
async function load(id?: number) {
	if (busy.value || !open.value || props.disabled || !user.isLogin || !user.login.token) return
	if (
		id !== undefined &&
		(id !== cancelId.value || !items.value?.some(i => i.id === id && i.state === 'pending'))
	)
		return
	note.value = ''
	busy.value = true
	const controller = new AbortController()
	task = controller
	const timer = window.setTimeout(() => controller.abort(), 20000)
	try {
		const result = await requestHealth(
			'amanda_schedule',
			id ? { action: 'cancel', id } : { action: 'list' },
			user.login.token,
			controller.signal
		)
		controller.signal.throwIfAborted()
		items.value = readSchedules(result)
		if (id)
			note.value = items.value.some(i => i.id === id && i.state === 'cancelled')
				? '已取消定时。'
				: '请刷新记录核对是否已取消。'
	} catch {
		if (task === controller) {
			items.value = undefined
			note.value = id
				? '未能确认取消，可能已经开始发送。请刷新记录核实。'
				: '暂时读不到定时记录，请刷新重试。'
		}
	} finally {
		window.clearTimeout(timer)
		if (task === controller) {
			task = undefined
			cancelId.value = 0
			busy.value = false
		}
	}
}
function show(initial?: ScheduledItem[]) {
	if (open.value || props.disabled || !user.isLogin || !user.login.token) return
	open.value = true
	if (Array.isArray(initial)) items.value = initial
	else void load()
}
function clear() {
	task?.abort()
	task = undefined
	items.value = undefined
	note.value = ''
	cancelId.value = 0
	busy.value = false
	open.value = false
}
watch(
	open,
	v => {
		if (!v) clear()
	},
	{ flush: 'sync' }
)
watch(() => [user.login.token, user.isLogin], clear, { flush: 'sync' })
onBeforeUnmount(clear)
defineExpose({ show })
</script>
<style scoped>
.schedules {
	max-height: 65vh;
	overflow: auto;
	overflow-wrap: anywhere;
	line-height: 1.55;
}
.line {
	display: flex;
	justify-content: space-between;
	gap: 8px;
	align-items: center;
	flex-wrap: wrap;
}
article {
	padding-block: 14px;
	border-top: 1px solid var(--color-border-1);
	margin-top: 12px;
}
p {
	margin: 8px 0;
}
.muted {
	font-size: 13px;
	color: var(--color-text-2);
}
</style>
