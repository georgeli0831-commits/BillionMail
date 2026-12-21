<template>
	<slot v-if="ready" :initial-status="ready" />
	<section v-else class="entry" role="status" aria-live="polite">
		<template v-if="checking">
			<n-spin size="small" />
			<span>正在打开邮件…</span>
		</template>
		<template v-else-if="expired && canRestore">
			<strong>登录已过期</strong>
			<span>重新登录后会回到邮件页面。</span>
			<n-button type="primary" @click="signIn">重新登录</n-button>
		</template>
		<template v-else>
			<strong>暂时无法打开邮件</strong>
			<span v-if="expired">请先保留其他标签中的草稿，再重新登录。</span>
			<span v-else>{{
				denied ? '请确认当前账号可以使用邮箱。' : '请检查网络连接，稍后再试。'
			}}</span>
			<n-button type="primary" @click="open">再试一次</n-button>
		</template>
	</section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import { useUserStore } from '@/store'
import { restoreWorkspaceSession } from '@/api/modules/okwhip-auth'
import { NoAccess, requestHealth } from '@/views/overview/mail-health'
import { readStatus, type AmandaStatus } from '../amanda'

const props = defineProps<{ canRestore: boolean; drafts?: boolean }>()
const user = useUserStore()
const ready = shallowRef<AmandaStatus>()
const expired = ref(false)
const denied = ref(false)
const checking = ref(false)
let current: AbortController | undefined

// One read before mounting any editors. Never restore the session over live
// edits, replay a mutation, or treat a forbidden response as an expired login.
async function open() {
	if (current || ready.value) return
	const task = new AbortController()
	current = task
	const timer = window.setTimeout(() => task.abort(), 16000)
	checking.value = true
	expired.value = denied.value = false
	let token = user.login.token
	const sameSession = () => !task.signal.aborted && user.login.token === token
	const status = async () => {
		if (!user.isLogin || !token || user.login.expire <= Date.now()) throw new NoAccess(401)
		return readStatus(
			await requestHealth('amanda_status', { review_id: 0 }, token, task.signal),
			[]
		)
	}
	try {
		let result: AmandaStatus
		try {
			result = await status()
		} catch (error) {
			if (
				!(error instanceof NoAccess) ||
				error.status !== 401 ||
				!props.canRestore ||
				!sameSession()
			)
				throw error
			const session = await Promise.race([
				restoreWorkspaceSession(),
				new Promise<never>((_, reject) => {
					task.signal.addEventListener('abort', () => reject(new Error()), { once: true })
				}),
			])
			if (!props.canRestore) throw error
			if (!sameSession()) return
			if (!session || !Number.isFinite(session.ttl) || session.ttl <= 0) throw error
			user.setLoginInfo({
				token: session.token,
				ttl: session.ttl,
				refresh_token: session.refreshToken || '',
			})
			token = session.token
			result = await status()
		}
		if (sameSession()) ready.value = result
	} catch (error) {
		expired.value = error instanceof NoAccess && error.status === 401
		denied.value = error instanceof NoAccess && error.status === 403
	} finally {
		window.clearTimeout(timer)
		current = undefined
		checking.value = false
	}
}
function signIn() {
	if (!props.canRestore || !expired.value || ready.value || current) return
	user.resetLoginInfo()
	window.location.assign(
		'/login?console_to=' + encodeURIComponent(props.drafts ? '/mail-drafts' : '/market?mode=amanda')
	)
}
function retryOnline() {
	if (!ready.value && !checking.value && !expired.value && !denied.value) void open()
}
onMounted(() => {
	window.addEventListener('online', retryOnline)
	void open()
})
onBeforeUnmount(() => {
	current?.abort()
	window.removeEventListener('online', retryOnline)
})
</script>

<style scoped>
.entry {
	min-height: 160px;
	display: flex;
	flex-direction: column;
	justify-content: center;
	align-items: center;
	gap: 12px;
	color: var(--color-text-2);
	text-align: center;
	padding: 24px 16px;
}
.entry strong {
	color: var(--color-text-1);
	font-size: 16px;
}
</style>
