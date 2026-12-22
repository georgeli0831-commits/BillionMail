<template>
	<div v-if="checking || message" role="status" class="mt-8px">
		<span>{{ checking ? '正在核对后台回执…' : message }}</span>
		<details v-if="hits.length">
			<summary>查看有发送记录的邮箱</summary>
			<ul>
				<li v-for="item in hits" :key="item.email">{{ item.email }} · {{ item.label }}</li>
			</ul>
		</details>
		<CompanyHistory
			v-if="!checking && matched"
			:companies="companies"
			:selected="selected"
			:groups="historyGroups" />
	</div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { matchHistory, sentLabel, type CompanyHistoryEntry } from '../send-history'
import CompanyHistory from './CompanyHistory.vue'
import type { GroupInfo } from '@/views/mail-groups/groups'
import { processedKeys } from '../sheet-recipients'

const props = defineProps<{
	addresses: string[]
	historyGroups?: GroupInfo[]
	historyRevision?: number
}>()
const selected = computed(() => processedKeys(props.addresses))
const companies = shallowRef<Map<string, CompanyHistoryEntry>>()
const matched = ref(false)
const user = useUserStore()
const checking = ref(false)
const hits = ref<{ email: string; label: string }[]>([])
const message = ref('')
let request: AbortController | undefined
function clear() {
	request?.abort()
	request = undefined
	checking.value = false
	hits.value = []
	matched.value = false
	companies.value = undefined
	message.value = ''
}
async function run(keys: string[]) {
	const task = new AbortController()
	request = task
	checking.value = true
	const timer = window.setTimeout(() => task.abort(), 20000)
	try {
		const data = await requestHealth('amanda_send_index', {}, user.login.token, task.signal)
		const result = await matchHistory(data, keys, task.signal)
		if (request !== task) return
		const matches = result.sent
		companies.value = result.companies
		matched.value = true
		let sent = 0
		let pending = 0
		for (const [email, entry] of matches) {
			if (entry.pending) pending++
			else sent++
			hits.value.push({ email, label: sentLabel(entry.sent_at, entry.pending, entry) })
		}
		message.value =
			'按后台回执核对，已发过 ' +
			sent +
			'，有退信 ' +
			[...matches.values()].filter(entry => entry.bounce_reason).length +
			'，结果待核实 ' +
			pending +
			'，未查到 ' +
			(keys.length - matches.size) +
			'。受理不保证送达。时间按北京时间显示。'
	} catch {
		if (request === task) message.value = '回执核对失败，请重试。'
	} finally {
		window.clearTimeout(timer)
		if (request === task) {
			request = undefined
			checking.value = false
		}
	}
}
function recheck() {
	clear()
	if (!props.addresses.length) return '请先选择需要核对的收件人。'
	const keys = processedKeys(props.addresses)
	if (keys.size !== props.addresses.length) return '请先检查重复或无效的地址。'
	void run([...keys])
	return ''
}
watch([() => user.login.token, () => user.isLogin], clear, { flush: 'sync' })
watch(
	[() => props.addresses, () => props.historyRevision],
	() => {
		clear()
		if (user.isLogin && user.login.token && props.addresses.length) message.value = recheck()
	},
	{ immediate: true }
)
onBeforeUnmount(clear)
defineExpose({ recheck, checking })
</script>
<style scoped>
summary {
	cursor: pointer;
}
ul {
	max-height: 200px;
	overflow: auto;
	overflow-wrap: anywhere;
}
</style>
