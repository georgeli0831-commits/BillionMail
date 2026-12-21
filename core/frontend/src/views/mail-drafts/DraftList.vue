<template>
	<section class="common-draft" aria-labelledby="common-title">
		<div class="bar">
			<h2 id="common-title">共用草稿</h2>
			<span class="muted">Amanda · 不含收件人</span>
		</div>
		<p v-if="loading.common" role="status">正在读取草稿…</p>
		<div v-else-if="failed.common" class="row" role="alert">
			<span>暂时没能读取共用草稿。</span><n-button @click="load('common')">重新读取</n-button>
		</div>
		<div v-else-if="common" class="row">
			<div class="details">
				<h3 dir="auto">{{ common.subject || '未填写标题' }}</h3>
				<p v-if="common.preview" class="snippet" dir="auto">{{ common.preview }}</p>
				<span class="muted"
					>{{ common.design ? '图文邮件' : '文字邮件' }} · {{ stamp(common.updated) }} 保存</span
				>
			</div>
			<n-button type="primary" @click="resume('common')">继续编辑</n-button>
		</div>
		<div v-else class="row">
			<div>
				<h3>还没有共用草稿</h3>
				<p class="muted">在 Amanda 写下标题或正文后，草稿会自动保存在这里。</p>
			</div>
			<n-button type="primary" @click="resume('common')">去写邮件</n-button>
		</div>
	</section>
	<section class="list-drafts" aria-labelledby="batch-title">
		<div class="bar">
			<h2 id="batch-title">名单草稿</h2>
			<span class="muted">含收件人和逐封修改 · 最近 20 份</span>
		</div>
		<p v-if="loading.list" role="status">正在读取名单…</p>
		<div v-else-if="failed.list" class="row" role="alert">
			<span>暂时没能读取名单草稿。</span><n-button @click="load('list')">重新读取</n-button>
		</div>
		<div v-else-if="!recent.length" class="row">
			<div>
				<h3>还没有名单草稿</h3>
				<p class="muted">选好收件人，点「核对并保存所选名单」，就能连同邮件一起保存。</p>
			</div>
			<n-button @click="router.push('/market?mode=amanda')">去选收件人</n-button>
		</div>
		<template v-else>
			<div v-for="item in recent" :key="item.review_ids.join(',')" class="row">
				<div>
					<h3>名单 #{{ item.review_ids[0] }} · {{ item.review_ids.length }} 组</h3>
					<span class="muted">{{ stamp(item.updated_at) }} 保存</span>
				</div>
				<n-button
					type="primary"
					secondary
					:aria-label="'继续编辑名单 #' + item.review_ids[0]"
					@click="resume(item.review_ids.join(','))"
					>继续编辑</n-button
				>
			</div>
		</template>
	</section>
	<p class="muted foot">打开草稿不会发信。发送前仍由你审核确认。</p>
</template>
<script setup lang="ts">
import { onMounted, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useUserStore } from '@/store'
import { requestHealth } from '@/views/overview/mail-health'
import { isSummary, type BatchSummary } from '../market/task/batch-draft'
import { showFields } from '../market/task/merge-copy'

const user = useUserStore()
const router = useRouter()
const common = ref<{ subject: string; preview: string; design: boolean; updated: number }>()
const recent = ref<BatchSummary[]>([])
type Kind = 'list' | 'common'
const loading = reactive({ common: true, list: true })
const failed = reactive({ common: false, list: false })
const tasks = new Map<Kind, AbortController>()
const stamp = (seconds: number) =>
	new Date(seconds * 1000).toLocaleString('zh-CN', {
		year: 'numeric',
		month: 'numeric',
		day: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
	})
const resume = (draft: string) => router.push({ path: '/market', query: { mode: 'amanda', draft } })

async function load(kind: Kind) {
	if (tasks.has(kind)) return
	const token = user.login.token
	const task = new AbortController()
	tasks.set(kind, task)
	loading[kind] = true
	failed[kind] = false
	const timer = window.setTimeout(() => task.abort(), 16000)
	try {
		if (!user.isLogin || !token) throw new Error()
		const data =
			kind === 'common'
				? await requestHealth(
						'amanda_compose_draft',
						{ action: 'get', channel: 'amanda' },
						token,
						task.signal
					)
				: await requestHealth('amanda_batch_draft', { action: 'list' }, token, task.signal)
		if (task.signal.aborted || !user.isLogin || token !== user.login.token || !data)
			throw new Error()
		if (kind === 'common') {
			if (
				data.channel !== 'amanda' ||
				!Number.isSafeInteger(data.version) ||
				data.version < 0 ||
				typeof data.subject !== 'string' ||
				typeof data.body !== 'string' ||
				data.body_mode !== 'plain' ||
				!Number.isSafeInteger(data.updated_at) ||
				data.updated_at < 0
			)
				throw new Error()
			const subject = showFields(data.subject).trim()
			const preview = showFields(data.body).trim().replace(/\s+/g, ' ').slice(0, 155)
			common.value =
				data.version && (subject || preview || data.design)
					? { subject, preview, design: !!data.design, updated: data.updated_at }
					: undefined
		} else {
			const items = data.recent ?? []
			if (!Array.isArray(items) || items.length > 20 || !items.every(isSummary)) throw new Error()
			recent.value = items
		}
	} catch {
		if (tasks.get(kind) === task) failed[kind] = true
	} finally {
		window.clearTimeout(timer)
		if (tasks.get(kind) === task) {
			tasks.delete(kind)
			loading[kind] = false
		}
	}
}
function clear() {
	for (const task of tasks.values()) task.abort()
	tasks.clear()
	common.value = undefined
	recent.value = []
	loading.list = loading.common = false
	failed.list = failed.common = true
}
watch(() => [user.login.token, user.isLogin], clear, { flush: 'sync' })
onMounted(() => {
	void load('common')
	void load('list')
})
onBeforeUnmount(clear)
</script>
<style scoped>
section {
	padding: clamp(14px, 2vw, 24px);
	border-radius: 9px;
	background: var(--color-bg-1);
	margin-bottom: 16px;
	box-shadow: 0 2px 12px #10263808;
}
.bar,
.row {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 12px;
	flex-wrap: wrap;
}
.bar {
	gap: 5px 12px;
	justify-content: flex-start;
	padding-bottom: 14px;
	border-bottom: 1px solid var(--color-border-1);
}
.row {
	padding: 16px 0 0;
}
.row + .row {
	margin-top: 16px;
	border-top: 1px solid var(--color-border-1);
}
.details {
	flex: 1 1 250px;
	min-width: 0;
	overflow-wrap: anywhere;
}
h2,
h3,
p {
	margin: 0;
}
h2 {
	font-size: 17px;
	font-weight: 600;
}
h3 {
	font-size: 15px;
	font-weight: 600;
	margin-bottom: 5px;
	overflow-wrap: anywhere;
}
.snippet {
	display: -webkit-box;
	-webkit-line-clamp: 2;
	-webkit-box-orient: vertical;
	overflow: hidden;
	margin-bottom: 8px;
	line-height: 1.6;
}
.muted {
	font-size: 13px;
	color: var(--color-text-2);
	line-height: 1.6;
}
.foot {
	text-align: center;
	padding-bottom: 16px;
}
[role='status'] {
	margin-top: 16px;
}
@media (max-width: 600px) {
	.row :deep(.n-button) {
		width: 100%;
		height: 42px;
	}
}
</style>
