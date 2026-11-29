<template>
	<n-modal
		v-model:show="show"
		preset="card"
		:title="initial ? '编辑开发策略' : '新建开发策略'"
		style="width: 900px; max-width: calc(100vw - 32px)"
		:mask-closable="!saving"
		:closable="!saving">
		<n-alert v-if="failed" type="error" class="mb-16px" role="alert"
			>保存失败。请检查字段、分组是否有效；版本冲突时关闭后重新加载。相同内容重试会保留操作编号。</n-alert
		>
		<n-form label-placement="top" @submit.prevent="save">
			<n-form-item label="策略名称"
				><n-input v-model:value="name" :maxlength="100" aria-label="策略名称"
			/></n-form-item>
			<n-form-item v-if="initial && !copy" label="策略状态"
				><n-select
					v-model:value="status"
					:options="[
						{ label: '启用', value: 'active' },
						{ label: '归档（保留历史）', value: 'archived' },
					]"
					aria-label="策略状态"
			/></n-form-item>
			<n-tabs type="line" animated>
				<n-tab-pane name="profile" tab="客户与来源">
					<div class="sourcing-grid">
						<n-form-item label="确认入库后的原版联系人分组"
							><n-select
								v-model:value="config.group_id"
								:options="groups"
								:loading="loadingGroups"
								placeholder="选择已有分组"
								aria-label="目标联系人分组"
						/></n-form-item>
						<n-form-item label="产品"
							><list-field v-model="config.products" label="产品"
						/></n-form-item>
						<n-form-item label="采购角色"
							><list-field v-model="config.buyer_roles" label="采购角色"
						/></n-form-item>
						<n-form-item label="排除说明"
							><list-field v-model="config.exclusions" label="排除说明"
						/></n-form-item>
						<n-form-item label="允许的数据来源"
							><n-select
								v-model:value="config.allowed_sources"
								multiple
								:options="sources"
								aria-label="允许的数据来源"
						/></n-form-item>
						<n-form-item label="需要补齐的字段"
							><list-field
								v-model="config.required_fields"
								label="需要补齐的字段"
								placeholder="例如 name、domain、email"
						/></n-form-item>
					</div>
				</n-tab-pane>
				<n-tab-pane name="filters" tab="关键词与筛选"
					><filters-editor v-model="config.filters"
				/></n-tab-pane>
				<n-tab-pane name="budget" tab="运行限额">
					<n-alert type="info" class="mb-16px"
						>按公司数、请求数、页面数及 token 限额管理。尚未配置搜索或 AI
						服务时不会产生模拟结果；此处不承诺美元费用上限。</n-alert
					>
					<div class="sourcing-grid">
						<n-form-item v-for="item in budgets" :key="item.key" :label="item.label"
							><n-input-number
								v-model:value="config[item.key]"
								:min="item.min"
								:max="item.max"
								:aria-label="item.label"
						/></n-form-item>
					</div>
				</n-tab-pane>
			</n-tabs>
			<p class="text-secondary">
				所有候选客户必须由业主确认入库。保存不会发信；每次修改都会生成新策略版本。
			</p>
			<n-flex justify="end"
				><n-button :disabled="saving" @click="show = false">取消</n-button
				><n-button
					type="primary"
					attr-type="submit"
					:loading="saving"
					:disabled="!name.trim() || !config.group_id"
					>{{ failed ? '重试保存' : '保存策略' }}</n-button
				></n-flex
			>
		</n-form>
	</n-modal>
</template>
<script setup lang="ts">
import { createStrategy, updateStrategy } from '@/api/modules/sourcing'
import { getGroupAll } from '@/api/modules/contacts/group'
import type { Strategy } from '@/types/sourcing'
import { defaultConfig, writeIntent, type Intent } from './state'
import ListField from './ListField.vue'
import FiltersEditor from './FiltersEditor.vue'
const props = defineProps<{ initial: Strategy | null; copy?: boolean }>()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ saved: [] }>()
const name = ref(''),
	status = ref('active'),
	config = ref(defaultConfig()),
	saving = ref(false),
	failed = ref(false),
	loadingGroups = ref(false)
const groups = ref<{ label: string; value: number }[]>([])
let intent: Intent | null = null
const sources = ['customs', 'open_data', 'trade_show', 'directory', 'vendor', 'manual', 'web'].map(
	(value, i) => ({
		value,
		label: [
			'海关出口文件',
			'公开数据',
			'展会名单',
			'企业目录',
			'授权供应商',
			'业主名单',
			'公开网页搜索与取证',
		][i],
	})
)
const budgets = [
	{ key: 'max_companies', label: '每次最多公司数', min: 1, max: 1000 },
	{ key: 'max_queries', label: '搜索请求数', min: 1, max: 100 },
	{ key: 'max_pages', label: '网页数', min: 1, max: 100 },
	{ key: 'max_model_calls', label: 'AI 调用次数', min: 0, max: 100 },
	{ key: 'max_tokens', label: 'AI token 限额', min: 0, max: 1000000 },
] as const
watch(show, async open => {
	if (!open) return
	name.value = props.initial ? props.initial.name + (props.copy ? ' 副本' : '') : ''
	status.value = props.initial?.status || 'active'
	config.value = props.initial ? structuredClone(toRaw(props.initial.config)) : defaultConfig()
	failed.value = false
	intent = null
	loadingGroups.value = true
	try {
		const data: unknown = await getGroupAll()
		const rows = Array.isArray(data)
			? data
			: data && typeof data === 'object' && 'list' in data && Array.isArray(data.list)
				? data.list
				: []
		groups.value = rows.flatMap((row: unknown) =>
			row &&
			typeof row === 'object' &&
			'id' in row &&
			'name' in row &&
			typeof row.id === 'number' &&
			typeof row.name === 'string'
				? [{ label: row.name, value: row.id }]
				: []
		)
	} catch {
		failed.value = true
	} finally {
		loadingGroups.value = false
	}
})
async function save() {
	if (saving.value || !name.value.trim() || config.value.group_id <= 0) return
	const normalized = structuredClone(toRaw(config.value))
	for (const key of ['include_all', 'include_any', 'exclude'] as const)
		normalized.filters[key] = normalized.filters[key]
			.map(item => ({ ...item, term: item.term.trim() }))
			.filter(item => item.term)
	const input = { name: name.value.trim(), config: normalized }
	intent = writeIntent(intent, {
		...input,
		id: props.initial?.id,
		version: props.initial?.version,
		status: status.value,
		copy: props.copy,
	})
	saving.value = true
	failed.value = false
	try {
		if (props.initial && !props.copy)
			await updateStrategy({
				...input,
				id: props.initial.id,
				version: props.initial.version,
				status: status.value,
				idempotency_key: intent.key,
			})
		else await createStrategy({ ...input, idempotency_key: intent.key })
		show.value = false
		emit('saved')
	} catch {
		failed.value = true
	} finally {
		saving.value = false
	}
}
</script>
<style scoped>
.sourcing-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
	gap: 0 20px;
}
</style>
