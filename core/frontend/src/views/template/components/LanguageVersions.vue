<template>
	<n-modal
		v-model:show="show"
		preset="card"
		title="邮件语言版本"
		class="language-modal"
		:style="{
			width: 'min(1120px, calc(100vw - 32px))',
			maxHeight: 'calc(100vh - 32px)',
			overflow: 'auto',
		}"
		:mask-closable="!busy"
		:closable="!busy"
		:close-on-esc="!busy">
		<n-space vertical :size="16">
			<n-alert type="info" :show-icon="false">
				原稿与 HTML／模块编辑保持原样。翻译会创建独立 HTML
				草稿，保留图片、链接、样式、变量及数字；请核对译文后再用于邮件。
			</n-alert>
			<n-alert v-if="error" type="error">{{ error }}</n-alert>
			<n-form label-placement="top">
				<n-form-item label="查看／选择作为翻译来源的版本">
					<n-select
						v-model:value="selected"
						:options="versionOptions"
						:disabled="busy || unresolved"
						@update:value="loadPreview" />
				</n-form-item>
				<n-grid :cols="3" :x-gap="16" responsive="screen" item-responsive>
					<n-form-item-gi span="3 m:1" label="原文语言">
						<n-select
							v-model:value="source"
							:options="sourceOptions"
							:disabled="busy || unresolved" />
					</n-form-item-gi>
					<n-form-item-gi span="3 m:1" label="生成语言">
						<n-select v-model:value="target" :options="languages" :disabled="busy || unresolved" />
					</n-form-item-gi>
					<n-form-item-gi span="3 m:1" label="已保存并启用的 AI 模型">
						<n-select
							v-model:value="model"
							:options="modelOptions"
							:disabled="busy || unresolved"
							placeholder="请先在设置中保存并启用供应商及模型" />
					</n-form-item-gi>
				</n-grid>
			</n-form>
			<n-space align="center">
				<n-button
					type="primary"
					:loading="busy"
					:disabled="!model || !selected || unresolved || source === target"
					@click="generate">
					生成新的语言草稿
				</n-button>
				<n-button :disabled="busy" @click="refresh">刷新版本与模型</n-button>
				<n-button v-if="request" :disabled="busy" @click="checkStatus">查询上次任务</n-button>
				<n-button v-if="unresolved" :loading="busy" @click="retrySame"
					>继续原请求（沿用同一任务）</n-button
				>
			</n-space>
			<p class="language-hint">
				会调用所选模型并消耗 API 额度。页面不会发送邮件，也不会自动重试模型调用。
			</p>
			<n-alert v-if="job" :type="job.state === 'failed' ? 'warning' : 'info'">
				{{ jobMessage }}
			</n-alert>
			<n-alert v-if="unresolved && !job" type="warning"
				>上次请求状态尚未确认。请查询任务或继续原请求，系统沿用同一任务号，避免重复调用。</n-alert
			>
			<VisualMail v-if="html" preview :value="html" />
			<p v-if="selected" class="language-hint">
				可切换回「原稿」对照。关闭此窗口后，可在模板列表中编辑新草稿；原稿的模块数据不会转换或覆盖。
			</p>
		</n-space>
	</n-modal>
</template>

<script setup lang="ts">
import {
	languageTemplate,
	languageVersions,
	translateTemplate,
	translationModels,
	translationStatus,
	type LanguageVersion,
	type TranslationJob,
	type TranslationModel,
	type TranslationRequest,
} from '@/api/modules/market/template-languages'
import { translationValidationMessage } from '../translation-validation'

const VisualMail = defineAsyncComponent(() => import('./VisualMail.vue'))
const emit = defineEmits<{ refresh: [] }>()
const show = ref(false)
const busy = ref(false)
const error = ref('')
const templateID = ref(0)
const selected = ref<number | null>(null)
const versions = ref<LanguageVersion[]>([])
const models = ref<TranslationModel[]>([])
const model = ref<string | null>(null)
const source = ref('auto')
const target = ref('en')
const html = ref('')
const request = ref<TranslationRequest | null>(null)
const job = ref<TranslationJob | null>(null)
const unresolved = computed(() => !!request.value && (!job.value || job.value.state === 'started'))
const languages = [
	{ value: 'en', label: 'English · 英语' },
	{ value: 'zh-CN', label: '简体中文' },
	{ value: 'es', label: 'Español · 西班牙语' },
	{ value: 'fr', label: 'Français · 法语' },
	{ value: 'de', label: 'Deutsch · 德语' },
	{ value: 'pt', label: 'Português · 葡萄牙语' },
	{ value: 'it', label: 'Italiano · 意大利语' },
	{ value: 'ar', label: 'العربية · 阿拉伯语' },
	{ value: 'ja', label: '日本語 · 日语' },
]
const sourceOptions = [{ value: 'auto', label: '自动识别' }, ...languages]
const versionOptions = computed(() =>
	versions.value.map(version => ({
		value: version.template_id,
		label: `${version.locale === 'source' ? '原稿' : languages.find(item => item.value === version.locale)?.label || version.locale} · ${version.name}`,
	}))
)
const modelOptions = computed(() =>
	models.value.map(item => ({
		value: JSON.stringify([item.supplier_name, item.model_id]),
		label: `${item.supplier_name} / ${item.title || item.model_id}`,
	}))
)
const jobMessage = computed(() => {
	if (job.value?.state === 'completed')
		return '语言草稿已保存。可切换版本预览，并在模板列表继续编辑。'
	if (job.value?.state === 'started') return '任务已登记，结果尚未确认；查询状态不会再次调用模型。'
	const reasons: Record<string, string> = {
		invalid_translation: '译文格式或数字／变量校验未通过',
		source_changed: '生成期间来源模板已改变',
		model_unconfirmed: '模型调用或结果未完成',
		save_unconfirmed: '保存结果需要核对',
	}
	const detail =
		job.value?.error_code === 'invalid_translation'
			? translationValidationMessage(job.value.validation_reason)
			: ''
	return `${reasons[job.value?.error_code || ''] || '本次翻译未完成'}${detail ? `（${detail}）` : ''}。没有创建新的语言草稿；不会自动重试。如需重新生成，请再次点击生成按钮（可能再次计费）。`
})
const storageKey = () => `okwhip-email-translation-${templateID.value}`
const report = () => {
	error.value = '操作未完成，请查看任务状态后再操作。'
}

async function loadPreview() {
	const id = selected.value
	if (!id) return
	try {
		const value = await languageTemplate(id)
		if (selected.value === id) html.value = value.html_content || ''
		const version = versions.value.find(item => item.template_id === id)
		source.value = version?.locale && version.locale !== 'source' ? version.locale : 'auto'
	} catch {
		report()
	}
}
async function refresh() {
	try {
		const [list, choices] = await Promise.all([
			languageVersions(templateID.value),
			translationModels(),
		])
		versions.value = list
		models.value = choices
		if (!modelOptions.value.some(item => item.value === model.value))
			model.value = modelOptions.value[0]?.value || null
		if (!list.some(item => item.template_id === selected.value))
			selected.value = list[0]?.template_id || null
	} catch {
		report()
	}
}
async function accept(value: TranslationJob) {
	job.value = value
	if (value.state === 'completed') {
		await refresh()
		selected.value = value.result_template_id
		await loadPreview()
		emit('refresh')
	}
	if (value.state !== 'started') sessionStorage.removeItem(storageKey())
}
async function checkStatus() {
	if (!request.value) return
	busy.value = true
	error.value = ''
	try {
		await accept(await translationStatus(request.value.idempotency_key))
	} catch {
		report()
	} finally {
		busy.value = false
	}
}
async function retrySame() {
	if (!request.value || busy.value) return
	busy.value = true
	error.value = ''
	try {
		await accept(await translateTemplate(request.value))
	} catch {
		report()
	} finally {
		busy.value = false
	}
}
async function generate() {
	if (!selected.value || !model.value || unresolved.value || busy.value) return
	const [supplier, id] = JSON.parse(model.value) as [string, string]
	request.value = {
		template_id: selected.value,
		source_language: source.value,
		target_language: target.value,
		supplier_name: supplier,
		model_id: id,
		idempotency_key: crypto.randomUUID(),
	}
	job.value = null
	// Store the non-secret request before I/O. Reloading can resume the exact
	// same reserved attempt without silently creating a second paid request.
	try {
		sessionStorage.setItem(storageKey(), JSON.stringify(request.value))
	} catch {
		error.value = '无法保存任务号，请允许当前页面的会话存储后再生成。'
		request.value = null
		return
	}
	await retrySame()
}
async function open(id: number) {
	if (busy.value) return
	templateID.value = id
	selected.value = id
	html.value = ''
	error.value = ''
	job.value = null
	request.value = null
	show.value = true
	try {
		const previous = sessionStorage.getItem(storageKey())
		if (previous) request.value = JSON.parse(previous) as TranslationRequest
	} catch {
		error.value = '上次任务记录无法读取，请先查询任务后再生成。'
	}
	await refresh()
	await loadPreview()
	if (request.value) await checkStatus()
}
defineExpose({ open })
</script>

<style scoped>
.language-hint {
	font-size: 13px;
	color: #666;
	margin: 0;
}
</style>
