<template>
	<modal
		:title="title"
		confirm-text="保存模板"
		:width="subjectOnly ? 'min(500px, 95vw)' : 'min(1100px, 96vw)'">
		<bt-form class="template-widget" label-placement="top" :model="form">
			<div v-if="!subjectOnly" class="template-info">
				<n-form-item :label="t('market.template.form.name')" path="temp_name">
					<n-input
						v-model:value="form.temp_name"
						:placeholder="$t('market.template.add.namePlaceholder')">
					</n-input>
				</n-form-item>
				<n-form-item :label="t('market.template.form.type')" path="add_type">
					<n-select
						v-model:value="form.add_type"
						:disabled="isEdit || !!form.html_content || saving"
						:options="typeOptions">
					</n-select>
				</n-form-item>
			</div>
			<n-form-item :label="t('market.template.form.subject')" path="subject">
				<div class="subject-line">
					<input
						ref="subjectInput"
						v-model="form.subject"
						aria-label="邮件标题"
						type="text"
						maxlength="220"
						:placeholder="t('market.template.form.subjectPlaceholder')"
						:disabled="saving" />
					<n-button @mousedown.prevent @click="insertSubject('contact')">标题加联系人</n-button>
					<n-button @mousedown.prevent @click="insertSubject('company')">标题加公司</n-button>
				</div>
			</n-form-item>
			<p v-if="subjectOnly">仅在 Amanda 载入模板后按表格替换联系人和公司。</p>
			<template v-else>
				<div class="template-tools">
					<strong>{{ typeLabel }} · 正文</strong>
					<bt-file-upload
						v-if="form.add_type === 0"
						mode="button"
						:is-upload="false"
						:accept="['html']"
						@change="handleFileUpload"
						>{{ $t('market.template.uploadHtml') }}</bt-file-upload
					>
					<n-button v-else @click="handlePreview">预览</n-button>
				</div>
				<div v-if="form.add_type === 1" class="h-580px">
					<email-editor v-model:config="form.drag_data" v-model:html="form.html_content" />
				</div>
				<VisualMail v-else v-model:value="form.html_content" :disabled="saving" />
			</template>
			<p v-if="notice" role="status">{{ notice }}</p>
		</bt-form>
	</modal>
</template>

<script lang="ts" setup>
import { UploadFileInfo } from 'naive-ui'
import { useModal } from '@/hooks/modal/useModal'
import { addTemplate, updateTemplate } from '@/api/modules/market/template'
import VisualMail from './VisualMail.vue'
import type { Template } from '../interface'

const { t } = useI18n()

const EmailEditor = defineAsyncComponent(() => import('@/features/EmailEditor/index.vue'))

const isEdit = ref(false)
const subjectOnly = ref(false)

const title = computed(() => {
	if (subjectOnly.value) return t('market.template.form.subject')
	return isEdit.value ? t('market.template.edit.title') : t('market.template.add.title')
})

const id = ref(0)
const subjectInput = ref<HTMLInputElement>()
const notice = ref('')
const saving = ref(false)
let fileVersion = 0

function insertSubject(field: 'contact' | 'company') {
	const input = subjectInput.value
	if (!input || saving.value) return
	const token = '{{' + field + '}}'
	if (input.value.length - (input.selectionEnd! - input.selectionStart!) + token.length > 220) {
		notice.value = '标题太长，请缩短后再插入。'
		return
	}
	input.setRangeText(token, input.selectionStart!, input.selectionEnd!, 'end')
	input.focus()
	form.subject = input.value
	notice.value = ''
}

const form = reactive({
	temp_name: '',
	subject: '',
	add_type: 0,
	html_content: '',
	drag_data: '',
})

const typeOptions = [
	{ label: t('market.template.types.html'), value: 0 },
	{ label: t('market.template.types.drag'), value: 1 },
]

const typeLabel = computed(() => {
	return typeOptions.find(item => item.value === form.add_type)?.label || ''
})

const handleFileUpload = (file: UploadFileInfo) => {
	if (saving.value || !file.file) return
	if (file.file.size > 2 * 1024 * 1024) {
		notice.value = '请使用不超过 2 MB 的 HTML 模板。'
		return
	}
	if (form.html_content && !window.confirm('用文件替换当前正文？未保存的修改会丢失。')) return
	const initial = form.html_content
	const version = ++fileVersion
	const reader = new FileReader()
	reader.onerror = () => {
		if (version === fileVersion) notice.value = '文件没有读出来，请重新选择。'
	}
	reader.onload = e => {
		if (version !== fileVersion || saving.value || form.html_content !== initial) return
		notice.value = ''
		form.html_content = e.target?.result as string
	}
	if (file.file) {
		reader.readAsText(file.file)
	}
}

const handlePreview = () => {
	// eslint-disable-next-line no-unused-vars
	const state = modalApi.getState<{ preview: (content: string) => void }>()
	if (state.preview) {
		state.preview(form.html_content)
	}
}

const [Modal, modalApi] = useModal({
	onChangeState: isOpen => {
		fileVersion++
		notice.value = ''
		if (isOpen) {
			const state = modalApi.getState<{
				isEdit: boolean
				type: number
				row?: Template
				subjectOnly?: boolean
			}>()
			const { row } = state
			isEdit.value = state.isEdit
			subjectOnly.value = state.subjectOnly === true
			if (state.type !== undefined) {
				form.add_type = state.type
			}
			if (row) {
				id.value = row.id
				form.temp_name = row.temp_name
				form.subject = row.subject ?? ''
				form.add_type = row.add_type
				form.html_content = row.html_content || ''
				form.drag_data = row.drag_data
			}
		} else {
			id.value = 0
			form.temp_name = ''
			form.subject = ''
			form.add_type = 0
			form.html_content = ''
			form.drag_data = ''
		}
	},
	onConfirm: async () => {
		if (saving.value) return false
		if (!subjectOnly.value && (!form.temp_name.trim() || !form.html_content.trim())) {
			notice.value = '请填写模板名称和邮件正文。'
			return false
		}
		saving.value = true
		notice.value = ''
		const version = ++fileVersion
		try {
			if (subjectOnly.value) {
				await updateTemplate({ id: id.value, subject: form.subject })
			} else if (isEdit.value) {
				await updateTemplate({ id: id.value, ...form })
			} else {
				await addTemplate({ ...form })
			}
			const state = modalApi.getState<{ refresh: () => void }>()
			state.refresh()
			if (version !== fileVersion) return false
		} catch {
			notice.value = '没有确认保存，请保留当前内容并重试。'
			return false
		} finally {
			saving.value = false
		}
	},
})
</script>

<style scoped>
.template-info {
	display: grid;
	grid-template-columns: minmax(0, 3fr) minmax(0, 1fr);
	gap: 12px;
}
.template-widget {
	min-width: 0;
	max-height: calc(100dvh - 170px);
	overflow: auto;
	padding: 6px 4px;
}
.subject-line,
.template-tools {
	display: flex;
	flex-wrap: wrap;
	width: 100%;
	gap: 8px;
	align-items: center;
}
.template-tools {
	justify-content: space-between;
	margin-bottom: 8px;
}
.subject-line input {
	min-width: 150px;
	box-sizing: border-box;
	flex: 1 1 280px;
	line-height: 32px;
	color: inherit;
	background: var(--color-bg-1);
	padding: 0 10px;
	border: 1px solid #dce1e6;
	border-radius: 4px;
}
@media (max-width: 640px) {
	.template-info {
		grid-template-columns: minmax(0, 1fr);
		gap: 0;
	}
	.subject-line input {
		font-size: 16px;
	}
}
</style>
