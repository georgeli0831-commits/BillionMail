<template>
	<section class="mail-check" aria-label="收件邮箱检查">
		<n-flex align="center">
			<n-button v-if="!busy" :disabled="disabled" @click="start">
				{{ rows.length ? '重新检查' : '检查所选邮箱' }}（{{ addresses.length }}）
			</n-button>
			<template v-else>
				<span role="status">正在检查域名 {{ done }} / {{ total }}</span>
				<n-button size="small" @click="clear">停止检查</n-button>
			</template>
			<small
				>只查询 @ 后的域名，不发信。线上由 Cloudflare
				查询，不传完整邮箱。域名能收信也不能证明具体邮箱存在。</small
			>
		</n-flex>
		<p v-if="failed" role="status">暂时无法检查，已保留全部勾选。可继续核对名单。</p>
		<template v-if="rows.length">
			<p role="status">
				疑似无效 {{ risks.length }} 人 · 无法确认 {{ issues.length - risks.length }} 人 ·
				域名已设置收信 {{ rows.length - issues.length }} 人
			</p>
			<ul v-if="issues.length" aria-label="建议核对的邮箱">
				<li v-for="row in issues" :key="row.address">
					<span>
						<bdi>{{ row.address }}</bdi>
						<small>{{ routeLabels[row.status] }}</small>
					</span>
					<n-button size="small" :disabled="disabled" @click="emit('exclude', [row.address])">
						取消勾选
					</n-button>
				</li>
			</ul>
			<n-flex v-if="issues.length" align="center">
				<n-button
					v-if="risks.length"
					:disabled="disabled"
					@click="
						emit(
							'exclude',
							risks.map(row => row.address)
						)
					">
					取消勾选疑似无效的 {{ risks.length }} 人
				</n-button>
				<n-button @click="clear">保留当前选择</n-button>
				<small>取消勾选不会删除客户。</small>
			</n-flex>
		</template>
	</section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { checkMailRoutes, likelyUnreachable, routeLabels, type MailRouteRow } from '../domain-check'

const props = defineProps<{ addresses: string[]; disabled: boolean }>()
const emit = defineEmits<{ exclude: [addresses: string[]] }>()
const user = useUserStore()
const rows = shallowRef<MailRouteRow[]>([])
const risks = computed(() => rows.value.filter(likelyUnreachable))
const issues = computed(() => [
	...risks.value,
	...rows.value.filter(row => row.status === 'unknown' || row.status === 'fallback'),
])
const busy = ref(false)
const failed = ref(false)
const done = ref(0)
const total = ref(0)
let active: AbortController | undefined

function clear() {
	active?.abort()
	active = undefined
	busy.value = failed.value = false
	rows.value = []
}

async function start() {
	if (busy.value || props.disabled || !props.addresses.length) return
	clear()
	busy.value = true
	const task = new AbortController()
	active = task
	const token = user.login.token
	// Each batch has its own deadline so a large list can keep making progress.
	let timeout: number | undefined
	try {
		const output = await checkMailRoutes(
			props.addresses,
			task.signal,
			(payload, signal) => {
				window.clearTimeout(timeout)
				timeout = window.setTimeout(() => task.abort(), 20000)
				return requestHealth('amanda_domain_check', payload, token, signal)
			},
			(count, size) => {
				done.value = count
				total.value = size
			}
		)
		if (active === task && !task.signal.aborted) rows.value = output
	} catch {
		if (active === task) failed.value = true
	} finally {
		window.clearTimeout(timeout)
		if (active === task) {
			active = undefined
			busy.value = false
		}
	}
}

watch(
	() => props.addresses.join('\n'),
	() => {
		// A finished report can be narrowed after individual deselections. A new
		// address or any edit during a request invalidates the old snapshot.
		const selected = new Set(props.addresses)
		const keep = rows.value.filter(row => selected.has(row.address))
		if (busy.value || keep.length !== selected.size) clear()
		else rows.value = keep
	},
	{ flush: 'sync' }
)
watch([() => user.login.token, () => user.isLogin, () => props.disabled], clear, { flush: 'sync' })
onBeforeUnmount(clear)
</script>

<style scoped>
.mail-check {
	display: grid;
	gap: 8px;
	min-width: 0;
	padding: 10px 12px;
	border: 1px solid var(--border-color, #dce3e8);
	border-radius: 6px;
}
.mail-check p,
.mail-check ul {
	margin: 0;
	padding: 0;
}
.mail-check ul {
	max-height: 240px;
	overflow: auto;
}
.mail-check li {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 10px;
	padding: 7px 0;
}
.mail-check span {
	min-width: 0;
	overflow-wrap: anywhere;
}
.mail-check small {
	display: block;
	font-size: 13px;
	opacity: 0.86;
}
</style>
