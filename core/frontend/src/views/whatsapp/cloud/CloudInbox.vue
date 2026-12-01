<template>
	<n-card title="官方接口收件箱" size="small">
		<template #header-extra
			><n-button size="small" :loading="loading" @click="load(page)">刷新</n-button></template
		>
		<n-alert v-if="error" type="warning" class="mb-12px">{{ error }}</n-alert>
		<n-empty v-else-if="!rows.length" description="还没有通过官方接口收到的消息" />
		<n-list v-else bordered>
			<n-list-item v-for="row in rows" :key="row.id">
				<n-space align="center" class="mb-4px"
					><n-tag v-if="row.wa_id" size="small">+{{ row.wa_id }}</n-tag
					><n-tag v-else size="small" type="warning"
						>仅用户名身份 {{ row.user_id }}（未提供电话，暂不能从这里回复）</n-tag
					><n-tag v-if="row.identity_id" size="small" type="success">已关联身份 #{{ row.identity_id }}</n-tag
					><n-tag v-else size="small" type="warning">未关联号码（不会自动成为潜客）</n-tag
					><n-tag v-if="row.window_open" size="small" type="info">24 小时窗口开启中</n-tag></n-space
				>
				<p class="whitespace-pre-wrap break-words">{{ messageText(row) }}</p>
				<p class="text-secondary">Meta 时间 {{ timeText(row.meta_timestamp) }}</p>
			</n-list-item>
		</n-list>
		<n-flex justify="space-between" align="center" class="mt-12px">
			<n-button size="small" :disabled="loading || page === 1" @click="load(page - 1)">上一页</n-button>
			<span>第 {{ page }} 页 · 共 {{ total }} 条</span>
			<n-button size="small" :disabled="loading || page * size >= total" @click="load(page + 1)">下一页</n-button>
		</n-flex>
	</n-card>
</template>

<script setup lang="ts">
// Okwhip modification, 2026-12-01: messages received through the signed webhook.
import { getCloudInbox, type CloudInbound } from '@/api/modules/whatsapp-cloud'

const size = 20
const rows = ref<CloudInbound[]>([]),
	total = ref(0),
	page = ref(1),
	loading = ref(false),
	error = ref('')

function messageText(row: CloudInbound) {
	if (row.type === 'text') return row.text
	if (row.type === 'image') return `[图片，未下载] ${row.caption}`
	return `[${row.type} 消息，内容未保存]`
}

const timeText = (ts: number) => (ts ? new Date(ts * 1000).toLocaleString() : '—')

async function load(next = 1) {
	loading.value = true
	try {
		const data = await getCloudInbox(size, (next - 1) * size)
		rows.value = Array.isArray(data?.list) ? data.list : []
		total.value = typeof data?.total === 'number' ? data.total : 0
		page.value = next
		error.value = ''
	} catch {
		error.value = '官方接口尚未启用，或收件箱暂时读取失败。'
	} finally {
		loading.value = false
	}
}

defineExpose({ load })
onMounted(() => load(1))
</script>
