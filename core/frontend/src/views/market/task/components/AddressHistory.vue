<template>
	<div v-if="checking || message" role="status" class="mt-8px">
		<span>{{ checking ? '正在核对后台回执…' : message }}</span>
		<details v-if="hits.length">
			<summary>查看有发送记录的邮箱</summary>
			<ul>
				<li v-for="item in hits" :key="item.email">{{ item.email }} · {{ item.label }}</li>
			</ul>
		</details>
	</div>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { matchHistory } from '../send-history'
import { processedKeys } from '../sheet-recipients'

const props = defineProps<{ addresses: string[] }>()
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
	message.value = ''
}
async function run(keys: string[]) {
	const task = new AbortController()
	request = task
	checking.value = true
	const timer = window.setTimeout(() => task.abort(), 20000)
	try {
		const data = await requestHealth('amanda_send_index', {}, user.login.token, task.signal)
		const matches = await matchHistory(data, keys, task.signal)
		if (request !== task) return
		let sent = 0
		for (const [email, entry] of matches) {
			if (entry.sent_at) sent++
			hits.value.push({
				email,
				label: entry.sent_at
					? '已发过 · ' +
						new Date(entry.sent_at * 1000).toLocaleDateString('zh-CN') +
						(entry.pending ? ' · 另有待核实' : '')
					: '结果待核实',
			})
		}
		message.value =
			'按后台回执核对，已发过 ' +
			sent +
			'，结果待核实 ' +
			(matches.size - sent) +
			'，未查到 ' +
			(keys.length - matches.size) +
			'。未查到不代表从未联系。'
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
watch([() => props.addresses, () => user.login.token, () => user.isLogin], clear, { flush: 'sync' })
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
