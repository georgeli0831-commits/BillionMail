<template>
	<n-card title="身份与会话" size="small">
		<n-space vertical>
			<n-input
				v-model:value="query"
				:disabled="disabled"
				:maxlength="200"
				placeholder="名称 / 账户 / 用户标识"
				aria-label="查找 WhatsApp 人工身份"
				@keyup.enter="search" />
			<n-collapse
				><n-collapse-item title="按关联公司及许可筛选" name="filters">
					<company-lookup v-model="company" :disabled="disabled" />
					<n-button v-if="company" text class="mt-8px" :disabled="disabled" @click="company = null"
						>清除公司条件</n-button
					>
					<n-select
						v-model:value="consent"
						:options="consentOptions"
						:disabled="disabled"
						class="mt-12px"
						aria-label="WhatsApp 许可筛选" />
					<n-checkbox v-model:checked="blocked" :disabled="disabled" class="mt-12px"
						>只看已加入本渠道禁联</n-checkbox
					>
				</n-collapse-item></n-collapse
			>
			<n-button :loading="loading" :disabled="disabled" @click="search">搜索 / 刷新</n-button>
			<n-empty
				v-if="!rows.list.length && !loading"
				description="还没有人工身份，请从已有公司创建。此列表不是已同步的 WhatsApp 收件箱。" />
			<n-spin :show="loading">
				<n-space vertical :size="8">
					<n-button
						v-for="identity in rows.list"
						:key="identity.id"
						class="identity-row"
						:type="identity.id === selectedID ? 'primary' : 'default'"
						:ghost="identity.id === selectedID"
						:disabled="disabled"
						@click="emit('select', identity.id)">
						<div class="identity-label">
							<strong>{{ identity.display_name }}</strong
							><span>{{ identity.account_ref }} · {{ identity.user_id }}</span
							><span>{{ identity.phone || '号码未登记' }}</span
							><n-space :size="6"
								><n-tag size="small">人工登记</n-tag
								><n-tag
									size="small"
									:type="
										identity.blocked || identity.consent_status === 'opted_out'
											? 'error'
											: 'default'
									"
									>{{
										identity.blocked ? '本渠道禁联' : consentLabels[identity.consent_status]
									}}</n-tag
								></n-space
							>
						</div>
					</n-button>
				</n-space>
			</n-spin>
			<n-flex justify="space-between" align="center"
				><n-button size="small" :disabled="disabled || loading || page <= 1" @click="move(-1)"
					>上一页</n-button
				><span>{{ page }} / {{ Math.max(1, Math.ceil(rows.total / PAGE_SIZE)) }}</span
				><n-button
					size="small"
					:disabled="disabled || loading || page * PAGE_SIZE >= rows.total"
					@click="move(1)"
					>下一页</n-button
				></n-flex
			>
			<small>共 {{ rows.total }} 个身份。切换页面保留当前详情。</small>
		</n-space>
	</n-card>
</template>
<script setup lang="ts">
import type { Page } from '@/types/sourcing'
import type {
	ConsentStatus,
	IdentityListInput,
	WhatsAppIdentity,
	SelectedCompany,
} from '@/types/whatsapp'
import CompanyLookup from './CompanyLookup.vue'
import { PAGE_SIZE, consentLabels, pageOffset } from './state'
const props = defineProps<{
	rows: Page<WhatsAppIdentity>
	selectedID: number
	offset: number
	loading: boolean
	disabled: boolean
}>()
const emit = defineEmits<{ search: [input: IdentityListInput]; select: [id: number] }>()
const query = ref(''),
	consent = ref<'' | ConsentStatus>(''),
	blocked = ref(false),
	company = ref<SelectedCompany | null>(null)
const page = computed(() => Math.floor(props.offset / PAGE_SIZE) + 1)
const consentOptions = [
	{ label: '全部许可状态', value: '' },
	...Object.entries(consentLabels).map(([value, label]) => ({ value, label })),
]
function load(number = 1) {
	emit('search', {
		company_id: company.value?.id || 0,
		query: query.value.trim(),
		consent_status: consent.value,
		blocked_only: blocked.value,
		limit: PAGE_SIZE,
		offset: pageOffset(number),
	})
}
function search() {
	load()
}
function move(delta: number) {
	load(page.value + delta)
}
onMounted(() => load())
</script>
<style scoped>
.identity-row {
	min-height: 44px;
	width: 100%;
	height: auto;
	padding: 12px;
}
.identity-label {
	display: flex;
	flex-direction: column;
	gap: 6px;
	white-space: normal;
	overflow-wrap: anywhere;
	text-align: left;
	width: 100%;
}
</style>
