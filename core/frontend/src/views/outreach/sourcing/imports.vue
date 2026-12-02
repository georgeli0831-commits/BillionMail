<template>
	<n-alert type="info" class="mb-16px"
		>将合法取得的海关、展会、公开数据或业主名单导入候选池。支持 CSV（UTF-8）、XLS、XLSX；文件在本机
		Worker 解析，服务器校验规范行后入库，不上传原文件。不自动抓取付费数据、不发送邮件。</n-alert
	>
	<n-alert v-if="error" type="error" class="mb-16px" role="alert">{{ error }}</n-alert>
	<n-alert v-if="result" type="success" class="mb-16px"
		>{{ result.batch_name || `导入批次 #${result.batch_id}` }} 已处理 {{ result.count }} 行；新增
		{{ result.new_count }}、复用 {{ result.reused_count }}、待审 {{ result.review_count }}、冲突
		{{ result.conflict_count }}。原资料和联系许可不会被覆盖。
		<n-button text type="primary" @click="openCandidates">查看客户开发候选资料</n-button>
		<n-button text type="primary" class="ml-8px" @click="openImportedBatch(result.batch_id)">
			打开本批次做群发预检
		</n-button>
		<p class="break-all">规范数据 SHA256：{{ result.canonical_payload_sha256 }}</p></n-alert
	>
	<n-card title="1. 选择策略与数据来源" class="mb-16px">
		<n-form label-placement="top" :disabled="busy">
			<div class="sourcing-grid">
				<n-form-item label="开发策略"
					><strategy-select v-model="selectedStrategy" label="导入开发策略" :disabled="busy"
				/></n-form-item>
				<n-form-item v-if="!selectedStrategy" label="默认客户开发策略">
					<n-popconfirm @positive-click="useDefaultStrategy"
						><template #trigger
							><n-button :loading="creatingDefault" :disabled="busy"
								>创建 / 使用默认海关候选策略</n-button
							></template
						>创建专用策略及隔离名单组；仅写入候选，仍需人工审核，不授予联系许可。</n-popconfirm
					>
				</n-form-item>
				<n-form-item label="数据类别"
					><n-select
						v-model:value="metadata.source_kind"
						:options="sources"
						aria-label="导入数据类别"
				/></n-form-item>
				<n-form-item label="来源名称"
					><n-input
						v-model:value="metadata.source_name"
						:maxlength="200"
						placeholder="填写实际导出平台或名单来源"
						aria-label="导入来源名称"
				/></n-form-item>
				<n-form-item label="采集时间（Unix 秒，UTC）"
					><n-input-number v-model:value="metadata.retrieved_at" :min="1" aria-label="导入采集时间"
				/></n-form-item>
			</div>
			<n-form-item label="取得方式 / 使用权利说明"
				><n-input
					v-model:value="metadata.terms_note"
					type="textarea"
					:maxlength="1000"
					aria-label="数据使用权利说明"
					placeholder="例如：本人账号导出，许可用于内部客户研究"
			/></n-form-item>
			<n-checkbox v-model:checked="metadata.terms_confirmed"
				>我确认有权使用这些数据进行客户研究与管理</n-checkbox
			>
		</n-form>
	</n-card>
	<n-card title="2. 本地解析与列映射" class="mb-16px">
		<input
			type="file"
			accept=".csv,.xls,.xlsx"
			aria-label="选择海关或客户数据文件"
			:disabled="busy"
			@change="chooseFile" />
		<p class="text-secondary">
			最多 5 MiB、10 个工作表；每次选择一个工作表，最多 1000 行数据、60 列、每格 2000
			字。复杂、加密、损坏或超限文件会拒绝。解析超过 10 秒会停止；这些措施不承诺浏览器内存硬上限。
		</p>
		<n-form-item v-if="sheets.length" label="选择工作表"
			><n-select
				v-model:value="sheetIndex"
				:options="sheets.map((label, value) => ({ label, value }))"
				:disabled="busy"
				aria-label="导入工作表"
				@update:value="selectSheet"
		/></n-form-item>
		<n-spin :show="parsing">
			<template v-if="parsed">
				<p>
					{{ filename }} · {{ parsed.sheet }} ·
					{{ parsed.rows.length }} 行数据。首行作为表头，空白物理行也保留并校验。
				</p>
				<n-alert type="info" class="mb-16px"
					>自动映射只是建议，请逐项核对。缺少的列留空；身份与类型使用规范代码，不从名称猜测。邮箱来源与邮箱有效性分开，文件中的“已验证”声明不会直接生效。</n-alert
				>
				<mapping-editor v-model="mapping" :columns="parsed.columns" :disabled="busy" />
				<n-alert type="info" class="my-12px"
					>电话、WhatsApp 链接与来源网址按文件声明保存，未抓取或独立核验公开性。普通电话不代表
					WhatsApp 账号、平台验证或营销许可。</n-alert
				>
				<n-button type="primary" :disabled="!ready || busy" :loading="previewing" @click="preview"
					>校验并预览</n-button
				>
			</template>
		</n-spin>
	</n-card>
	<n-card v-if="previewData" title="3. 核对预览并确认导入">
		<import-preview-panel :preview="previewData" />
		<n-checkbox v-model:checked="importConfirmed" class="my-16px"
			>我已核对策略、来源、列映射和预览；只导入候选，不批准发信</n-checkbox
		>
		<n-popconfirm @positive-click="commit"
			><template #trigger
				><n-button
					type="primary"
					:loading="committing"
					:disabled="!importConfirmed || !!previewData.errors.length || committing || !!result"
					>确认导入 {{ previewData.count }} 家候选公司</n-button
				></template
			>确认创建这一批候选资料？相同操作重试不会重复创建。</n-popconfirm
		>
	</n-card>
</template>
<script setup lang="ts">
import { ensureCustomsStrategy } from '@/api/modules/customer-batches'
import { previewImport, commitImport } from '@/api/modules/sourcing'
import type { ImportInput, ImportPreview, ImportResult, Strategy } from '@/types/sourcing'
import type { ParsedSheet } from './parser-core'
import { parseLocalFile, declaredFileHash } from './parser-client'
import { suggestMapping } from './import-fields'
import MappingEditor from './MappingEditor.vue'
import StrategySelect from './StrategySelect.vue'
import { writeIntent, type Intent } from './state'
import ImportPreviewPanel from './ImportPreview.vue'
const router = useRouter()
const route = useRoute()
const creatingDefault = ref(false)
const defaultKey = crypto.randomUUID()
async function useDefaultStrategy() {
	creatingDefault.value = true
	try {
		selectedStrategy.value = await ensureCustomsStrategy(defaultKey)
	} catch {
		error.value = '默认策略创建或读取失败，请刷新重试，或选择其他策略。'
	} finally {
		creatingDefault.value = false
	}
}
function openCandidates() {
	router.push({ name: 'OutreachCompanies', query: { strategy_id: selectedStrategy.value?.id } })
}
function openImportedBatch(importID: number) {
	router.push({
		name: 'OutreachBatches',
		query: { origin_kind: 'import', origin_id: String(importID) },
	})
}
const selectedStrategy = ref<Strategy | null>(null),
	sheets = ref<string[]>([]),
	sheetIndex = ref(0),
	parsed = ref<ParsedSheet | null>(null),
	filename = ref(''),
	declaredSHA = ref(''),
	mapping = ref<Record<string, number | null>>({})
const metadata = reactive({
	source_kind: (route.query.from === 'batches'
		? 'manual'
		: 'customs') as ImportInput['source_kind'],
	source_name: '',
	terms_note: '',
	terms_confirmed: false,
	retrieved_at: Math.floor(Date.now() / 1000),
})
const error = ref(''),
	parsing = ref(false),
	previewing = ref(false),
	committing = ref(false),
	previewData = ref<ImportPreview | null>(null),
	result = ref<ImportResult | null>(null),
	importConfirmed = ref(false)
const busy = computed(
	() => parsing.value || previewing.value || committing.value || creatingDefault.value
)
const ready = computed(
	() =>
		selectedStrategy.value &&
		metadata.source_name.trim() &&
		metadata.terms_note.trim() &&
		metadata.terms_confirmed &&
		mapping.value.name !== null &&
		mapping.value.name !== undefined
)
const sources = ['customs', 'open_data', 'trade_show', 'directory', 'vendor', 'manual'].map(
	(value, i) => ({
		value,
		label: ['海关数据', '公开数据', '展会名单', '企业目录', '授权供应商', '业主名单'][i],
	})
)
let file: File | null = null,
	sequence = 0,
	snapshot: ImportInput | null = null,
	intent: Intent | null = null
function resetPreview() {
	previewData.value = null
	snapshot = null
	importConfirmed.value = false
	result.value = null
	intent = null
}
watch([metadata, mapping, selectedStrategy], resetPreview, { deep: true })
async function chooseFile(event: Event) {
	const selected = (event.target as HTMLInputElement).files?.[0]
	if (!selected) return
	file = selected
	filename.value = selected.name
	parsed.value = null
	sheets.value = []
	declaredSHA.value = ''
	resetPreview()
	error.value = ''
	const current = ++sequence
	parsing.value = true
	try {
		const [names, hash] = await Promise.all([parseLocalFile(selected), declaredFileHash(selected)])
		if (current !== sequence) return
		if (!Array.isArray(names)) throw new Error('工作表读取失败。')
		sheets.value = names
		declaredSHA.value = hash
		sheetIndex.value = 0
		await selectSheet(0)
	} catch (reason) {
		if (current === sequence)
			error.value = reason instanceof Error ? reason.message : '本地解析失败。'
	} finally {
		if (current === sequence) parsing.value = false
	}
}
async function selectSheet(value: number) {
	if (!file) return
	resetPreview()
	parsed.value = null
	error.value = ''
	parsing.value = true
	const current = ++sequence
	try {
		const data = await parseLocalFile(file, value)
		if (current === sequence && !Array.isArray(data)) {
			parsed.value = data
			mapping.value = suggestMapping(data.columns)
		}
	} catch (reason) {
		if (current === sequence)
			error.value = reason instanceof Error ? reason.message : '本地解析失败。'
	} finally {
		if (current === sequence) parsing.value = false
	}
}
function input(): ImportInput {
	const strategy = selectedStrategy.value
	if (!strategy || !parsed.value) throw new Error('请选择策略和有效工作表。')
	const value: ImportInput = {
		strategy_id: strategy.id,
		strategy_version: strategy.version,
		...metadata,
		file_name: filename.value,
		client_declared_sha256: declaredSHA.value,
		columns: parsed.value.columns,
		rows: parsed.value.rows,
		mapping: Object.fromEntries(
			Object.entries(mapping.value).filter(
				(entry): entry is [string, number] => typeof entry[1] === 'number'
			)
		),
	}
	if (new TextEncoder().encode(JSON.stringify({ import: value })).byteLength > 4 * 1024 * 1024)
		throw new Error('规范行数据超过 4 MiB，请拆分源文件。')
	// Parsed rows are reactive arrays in the UI. JSON canonicalisation copies
	// them without passing Vue proxies to structuredClone or retaining live edits.
	return JSON.parse(JSON.stringify(value)) as ImportInput
}
async function preview() {
	if (!ready.value || busy.value) return
	error.value = ''
	previewing.value = true
	result.value = null
	importConfirmed.value = false
	try {
		snapshot = input()
		previewData.value = await previewImport(snapshot)
		intent = null
	} catch (reason) {
		previewData.value = null
		snapshot = null
		error.value =
			reason instanceof Error
				? reason.message
				: '服务端校验失败。请检查来源、映射和数据；不会写入候选资料。'
	} finally {
		previewing.value = false
	}
}
async function commit() {
	if (
		!snapshot ||
		!importConfirmed.value ||
		previewData.value?.errors.length ||
		committing.value ||
		result.value
	)
		return
	intent = writeIntent(intent, snapshot)
	committing.value = true
	error.value = ''
	try {
		result.value = await commitImport(snapshot, intent.key)
		importConfirmed.value = false
	} catch {
		error.value =
			'导入未确认成功。请保留当前页面并重试，相同内容使用同一操作编号；不要重复创建批次。'
	} finally {
		committing.value = false
	}
}
</script>
<style scoped>
.sourcing-grid {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
	gap: 0 20px;
}
input[type='file'] {
	max-width: 100%;
}
</style>
