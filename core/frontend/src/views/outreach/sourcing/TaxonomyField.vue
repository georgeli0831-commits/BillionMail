<template>
	<div class="w-full min-w-0">
		<n-select
			:value="multiple ? model : model[0] || null"
			:multiple="multiple"
			filterable
			tag
			clearable
			:filter="matchesOption"
			:options="options"
			:loading="loading || busy"
			:disabled="busy"
			:placeholder="`选择或输入${label}，回车新增`"
			:aria-label="label"
			@search="search"
			@update:value="change" />
		<small v-if="error" class="block text-red-600" role="alert">{{ error }}</small>
		<n-flex class="mt-4px" align="center" :wrap="true">
			<small>新增项会保存到本后台，供下次选择。</small>
			<n-button text size="tiny" @click="manage = !manage">{{
				manage ? '收起选项' : '管理可选项'
			}}</n-button>
			<n-button v-if="failed" text size="tiny" @click="load(query)">重试读取</n-button>
			<n-button v-if="saveFailed" text size="tiny" :disabled="busy" @click="change(model)"
				>重试保存选项</n-button
			>
		</n-flex>
		<div v-if="manage" class="mt-8px">
			<small v-if="!items.length">暂无已保存选项，可直接在上方输入。</small>
			<n-flex
				v-for="item in items"
				:key="item.id"
				justify="space-between"
				align="center"
				class="mb-4px">
				<span class="break-all">{{ item.label }}</span>
				<n-popconfirm @positive-click="archive(item)">
					<template #trigger
						><n-button text size="tiny" :disabled="busy">移出选项</n-button></template
					>
					仅移出可选词库，已保存的客户和策略内容会保留。重新输入可恢复该选项。
				</n-popconfirm>
			</n-flex>
			<small v-if="total > items.length">显示前 50 项；输入关键词可查找更多。</small>
		</div>
	</div>
</template>
<script setup lang="ts">
import { archiveTaxonomy, listTaxonomy, saveTaxonomy } from '@/api/modules/sourcing-taxonomy'
import type { TaxonomyKind, TaxonomyLabel } from '@/api/modules/sourcing-taxonomy'
import { taxonomyKey, taxonomyValues } from './taxonomy-state'
import { writeIntent, type Intent } from './state'
const props = withDefaults(
	defineProps<{ kind: TaxonomyKind; label: string; multiple?: boolean }>(),
	{ multiple: true }
)
const model = defineModel<string[]>({ required: true })
const items = ref<TaxonomyLabel[]>([]),
	total = ref(0),
	query = ref('')
const loading = ref(false),
	busy = ref(false),
	failed = ref(false),
	saveFailed = ref(false),
	error = ref(''),
	manage = ref(false)
let sequence = 0
const pendingSaves = new Map<string, Intent>()
let archiveIntent: Intent | null = null
const options = computed(() => {
	const values = new Map(items.value.map(item => [taxonomyKey(item.label), item.label]))
	for (const item of model.value) values.set(taxonomyKey(item), item)
	return [...values.values()].map(value => ({ label: value, value }))
})
async function load(value: string) {
	const current = ++sequence
	loading.value = true
	failed.value = false
	try {
		const page = await listTaxonomy(props.kind, value)
		if (current === sequence) {
			items.value = page.list
			total.value = page.total
			if (error.value.startsWith('词库读取失败')) error.value = ''
		}
	} catch {
		if (current === sequence) {
			failed.value = true
			error.value = '词库读取失败；可重试，已有客户内容不会丢失。'
		}
	} finally {
		if (current === sequence) loading.value = false
	}
}
function matchesOption(pattern: string, option: unknown) {
	if (typeof option !== 'object' || !option || !('label' in option)) return false
	return (
		typeof option.label === 'string' && taxonomyKey(option.label).includes(taxonomyKey(pattern))
	)
}
function search(value: string) {
	query.value = value
	void load(value)
}
async function change(value: string | string[] | null) {
	const values = taxonomyValues(value)
	if (values.length > 20 || values.some(item => [...item].length > 100)) {
		error.value = '最多 20 项，每项不超过 100 字。'
		return
	}
	const previous = new Set(model.value.map(taxonomyKey))
	for (const label of values) {
		const key = taxonomyKey(label)
		if (!previous.has(key) && !items.value.some(item => taxonomyKey(item.label) === key)) {
			pendingSaves.set(key, writeIntent(pendingSaves.get(key) || null, { kind: props.kind, label }))
		}
	}
	model.value = values
	busy.value = true
	saveFailed.value = false
	error.value = ''
	try {
		// A stable key is retained after a lost response; never auto-retry writes.
		const saved: string[] = []
		for (const label of values) {
			const existing = items.value.find(item => taxonomyKey(item.label) === taxonomyKey(label))
			if (existing) {
				saved.push(existing.label)
				continue
			}
			const key = taxonomyKey(label)
			const intent = pendingSaves.get(key)
			// Existing snapshot values (including archived options) stay usable without
			// silently restoring them when an unrelated field selection changes.
			if (!intent) {
				saved.push(label)
				continue
			}
			const item = await saveTaxonomy(props.kind, label, intent.key)
			saved.push(item.label)
			items.value = [...items.value.filter(old => old.id !== item.id), item]
			pendingSaves.delete(key)
		}
		model.value = saved
		query.value = ''
	} catch {
		saveFailed.value = true
		error.value = '字段内容已保留，但可复用选项保存未确认，请点击重试保存选项。'
	} finally {
		busy.value = false
	}
}
async function archive(item: TaxonomyLabel) {
	busy.value = true
	error.value = ''
	try {
		archiveIntent = writeIntent(archiveIntent, { id: item.id, version: item.version })
		await archiveTaxonomy(item, archiveIntent.key)
		archiveIntent = null
		await load(query.value)
	} catch {
		error.value = '移出选项失败或版本已变化，请刷新后重试。'
	} finally {
		busy.value = false
	}
}
onMounted(() => load(''))
</script>
