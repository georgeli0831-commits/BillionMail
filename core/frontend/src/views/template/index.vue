<template>
	<div class="template-home">
		<TemplateLayout />
		<div class="bt-title">{{ t('template.template') }}</div>
		<bt-table-layout>
			<template #toolsLeft>
				<n-button type="primary" @click="handleConfirmTemplateType('HTML')">可视新建模板</n-button>
				<n-button @click="handleAdd"> AI 或模块模板 </n-button>
				<n-button @click="router.push('/mail-design')">图文排版</n-button>
			</template>
			<template #toolsRight>
				<bt-search
					v-model:value="tableParams.keyword"
					:width="240"
					:placeholder="t('market.template.search.namePlaceholder')"
					@search="() => getTableData(true)">
				</bt-search>
			</template>
			<template #table>
				<div v-if="compact && tableList.length" class="template-cards">
					<article v-for="row in tableList" :key="row.id">
						<strong>{{ row.temp_name }}</strong>
						<p>{{ row.subject || '未设置标题' }}</p>
						<n-flex>
							<n-button type="primary" @click="handleEdit(row)">{{
								row.add_type === 2 ? 'AI 草稿' : '编辑'
							}}</n-button>
							<n-button @click="handlePreview(row.html_content)">预览</n-button>
							<n-button @click="handleEditSubject(row)">标题</n-button>
							<n-button @click="languageVersionsRef?.open(row.id)">语言版本</n-button>
							<n-button v-if="row.add_type !== 2" @click="handleDuplicate(row)">复制</n-button>
							<n-button @click="handleDelete(row)">删除</n-button>
						</n-flex>
					</article>
				</div>
				<n-data-table v-else :loading="loading" :columns="columns" :data="tableList">
					<template #empty>
						<bt-table-help> </bt-table-help>
					</template>
				</n-data-table>
			</template>
			<template #pageRight>
				<n-pagination
					v-if="compact"
					v-model:page="tableParams.page"
					:page-size="tableParams.page_size"
					:item-count="tableTotal"
					:page-slot="3"
					@update:page="() => getTableData()" />
				<bt-table-page
					v-else
					v-model:page="tableParams.page"
					v-model:page-size="tableParams.page_size"
					:item-count="tableTotal"
					@refresh="getTableData">
				</bt-table-page>
			</template>
			<template #modal>
				<form-modal />
				<preview-modal />
			</template>
		</bt-table-layout>
	</div>
	<!-- Create template modal -->
	<CreateTplModal ref="createTemplateModalRef" @confirm-type="handleConfirmTemplateType" />
	<LanguageVersions ref="languageVersionsRef" @refresh="getTableData" />
</template>

<script lang="tsx" setup>
import { DataTableColumns, NButton, NFlex, NTag } from 'naive-ui'
import { useMediaQuery } from '@vueuse/core'
import { useModal } from '@/hooks/modal/useModal'
import { useTableData } from '@/hooks/useTableData'
import { confirm, formatTime } from '@/utils'
import {
	deleteTemplate,
	duplicateTemplate,
	getTemplateList,
	updateTemplate,
} from '@/api/modules/market/template'
import { isDesignTemplate } from '../mail-design/design'
import type { Template, TemplateParams } from './interface'

// import TemplateAdd from './components/TemplateAdd.vue'
import TemplateLayout from './components/TemplateLayout.vue'
import TemplateForm from './components/TemplateForm.vue'
import TemplatePreview from './components/TemplatePreview.vue'
import CreateTplModal from './components/CreateTplModal.vue'
import LanguageVersions from './components/LanguageVersions.vue'

const compact = useMediaQuery('(max-width: 1000px)')
const router = useRouter()

const { t } = useI18n()
const createTemplateModalRef = ref()
const languageVersionsRef = ref<InstanceType<typeof LanguageVersions>>()
const { tableParams, tableList, loading, tableTotal, getTableData } = useTableData<
	Template,
	TemplateParams
>({
	loading: true,
	immediate: false,
	params: {
		page: 1,
		page_size: 10,
		keyword: '',
	},
	fetchFn: getTemplateList,
})
/**
 * @description Preprocess template data
 */
const getNewTableData = async () => {
	await getTableData()
	tableList.value.forEach(item => {
		item.isEdit = false
		item.edit_name = ''
	})
}

getNewTableData()

// Table columns
const columns = ref<DataTableColumns<Template>>([
	{
		key: 'temp_name',
		title: t('market.template.columns.name'),
		minWidth: 120,
		ellipsis: {
			tooltip: true,
		},
		render: row => {
			if (!row.isEdit) {
				return (
					<div class="flex justify-start gap-1.25 items-center">
						<NButton
							type="primary"
							text
							onClick={() => {
								handleEdit(row)
							}}>
							{row.temp_name}
						</NButton>
						<i
							class="i-ci:edit-pencil-line-01 text-14px cursor-pointer"
							onClick={() => {
								row.isEdit = true
								row.edit_name = row.temp_name
							}}></i>
					</div>
				)
			} else {
				return (
					<div class="flex justify-start gap-1.25 items-center">
						<n-input class="edit-domain-input" v-model:value={row.edit_name}></n-input>
						<n-button
							text
							type="info"
							class="text-12px"
							onClick={() => confirmUpdateTemplateName(row)}>
							{t('market.template.edit.confirm')}
						</n-button>
						<n-button
							text
							type="default"
							onClick={() => {
								row.isEdit = false
								row.edit_name = ''
							}}>
							{t('market.template.edit.cancel')}
						</n-button>
					</div>
				)
			}
		},
	},
	{
		key: 'add_type',
		title: t('market.template.columns.type'),
		minWidth: 140,
		render: row => {
			if (row.add_type === 1) {
				return (
					<NTag size="small" bordered={false} type="primary">
						{t('market.template.types.drag')}
					</NTag>
				)
			} else if (row.add_type === 0) {
				return (
					<NTag size="small" bordered={false} type="info">
						{t('market.template.types.html')}
					</NTag>
				)
			} else if (row.add_type == 2) {
				return (
					<NTag size="small" bordered={false} type="success">
						{t('market.template.types.ai')}
					</NTag>
				)
			}
		},
	},
	{
		key: 'create_time',
		title: t('market.template.columns.createdAt'),
		minWidth: 140,
		render: row => formatTime(row.create_time),
	},
	{
		title: t('common.columns.actions'),
		key: 'actions',
		align: 'right',
		width: 330,
		render: row => (
			<NFlex inline={true}>
				{row.add_type === 2 && row.chat_id && (
					<NButton type="primary" text={true} onClick={() => handleEditSubject(row)}>
						{t('market.template.form.subject')}
					</NButton>
				)}
				<NButton type="primary" text={true} onClick={() => languageVersionsRef.value?.open(row.id)}>
					语言版本 / 翻译
				</NButton>
				<NButton
					type="primary"
					text={true}
					onClick={() => {
						handlePreview(row.html_content)
					}}>
					{t('common.actions.preview')}
				</NButton>
				<NButton
					type="primary"
					text={true}
					onClick={() => {
						handleEdit(row)
					}}>
					{t('common.actions.edit')}
				</NButton>
				<NButton
					type="primary"
					text={true}
					disabled={row.add_type == 2}
					onClick={() => {
						handleDuplicate(row)
					}}>
					{t('market.template.actions.duplicate')}
				</NButton>
				<NButton
					type="error"
					text={true}
					onClick={() => {
						handleDelete(row)
					}}>
					{t('common.actions.delete')}
				</NButton>
			</NFlex>
		),
	},
])

const [FormModal, formModalApi] = useModal({
	component: TemplateForm,
	state: {
		isEdit: false,
		refresh: getTableData,
		preview: (html: string) => {
			handlePreview(html)
		},
	},
})

// Handle add template
const handleAdd = () => {
	createTemplateModalRef.value.open()
}

// Confirm choose template type
const handleConfirmTemplateType = (type: string) => {
	createTemplateModalRef.value?.close()
	if (type == 'Drag') {
		formModalApi.setState({ isEdit: false, type: 1, row: null, subjectOnly: false })
	} else if (type == 'HTML') {
		formModalApi.setState({ isEdit: false, type: 0, row: null, subjectOnly: false })
	}
	formModalApi.open()
}

// Confirm update template's name
const confirmUpdateTemplateName = async (row: Template) => {
	const name = row.edit_name as string
	await updateTemplate({ id: row.id, temp_name: name })
	row.temp_name = name
	row.isEdit = false
}
// Handle edit
const handleEdit = (row: Template) => {
	if (isDesignTemplate(row)) {
		router.push({ path: '/mail-design', query: { edit: row.id } })
	} else if (row.add_type == 2 && row.chat_id) {
		router.push({ name: 'ai-template', params: { chatId: row.chat_id } })
	} else {
		formModalApi.setState({ isEdit: true, row, subjectOnly: false })
		formModalApi.open()
	}
}

function handleEditSubject(row: Template) {
	if (isDesignTemplate(row)) return handleEdit(row)
	formModalApi.setState({ isEdit: true, row, subjectOnly: true })
	formModalApi.open()
}

const [PreviewModal, previewModalApi] = useModal({
	component: TemplatePreview,
})

// Handle preview
const handlePreview = (html: string) => {
	previewModalApi.setState({ html })
	previewModalApi.open()
}

// Handle duplicate
const handleDuplicate = async (row: Template) => {
	await duplicateTemplate({ id: row.id })
	getTableData()
}

// Handle delete
const handleDelete = (row: Template) => {
	confirm({
		title: t('market.template.delete.title'),
		content: t('market.template.delete.confirm', { name: row.temp_name }),
		confirmText: t('common.actions.delete'),
		confirmType: 'error',
		onConfirm: async () => {
			await deleteTemplate({ id: row.id })
			getTableData()
		},
	})
}
</script>

<style lang="scss" scoped>
.template-home {
	padding: 20px;
	min-width: 0;
}
.template-cards {
	display: grid;
	gap: 12px;
	grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
}
.template-cards article {
	padding: 14px;
	background: var(--color-bg-1);
	border-radius: 8px;
	overflow-wrap: anywhere;
}
.template-cards p {
	margin-block: 6px 12px;
}
@media (max-width: 640px) {
	.template-home {
		padding: 10px;
	}
}
.template-container {
	padding: 16px;
	background-color: #fff;
	border-radius: 3px;

	.action-bar {
		display: flex;
		justify-content: space-between;
		margin-bottom: 16px;
	}
}

:deep(.edit-domain-input) {
	height: 26px;

	.n-input__input-el {
		height: 26px;
	}
}
</style>
