<template>
	<div class="p-24px whatsapp-workspace">
		<n-flex justify="space-between" align="center" class="mb-16px"
			><div>
				<h1 class="text-24px font-600 m-0">WhatsApp</h1>
				<p class="text-secondary">关联已有公司，记录人工沟通、准备草稿并安排跟进。</p>
			</div>
			<n-space v-if="topPane === 'workspace'"
				><n-button :disabled="state.writing" @click="session.metadata()">刷新连接状态</n-button
				><n-button type="primary" :disabled="!available || state.writing" @click="create"
					>新增人工身份</n-button
				></n-space
			></n-flex
		>
		<n-tabs v-model:value="topPane" type="line" animated>
			<n-tab-pane name="workspace" tab="沟通工作台" display-directive="show">
				<n-alert v-if="transferNotice" type="info" class="mb-16px" role="status">{{
					transferNotice
				}}</n-alert>
				<n-alert type="info" class="mb-16px"
					><n-space align="center"
						><n-tag type="warning">{{ available ? '未接通 · 人工工作区' : '状态待核对' }}</n-tag
						><span
							>Cloud API 尚未配置。官方 24
							小时窗口：未接通，窗口未知。此页不会发送消息、同步收件或扫码登录；图片仅保存引用，草稿不代表已发送。</span
						></n-space
					></n-alert
				>
				<n-alert v-if="state.error" type="error" class="mb-16px" role="alert">{{
					state.error
				}}</n-alert>
				<div class="workspace-columns">
					<identity-list
						:rows="state.list"
						:selected-i-d="state.selectedID"
						:offset="state.listOffset"
						:loading="state.listLoading"
						:disabled="state.writing || !available"
						@search="session.list($event)"
						@select="session.select($event)" />
					<div class="workspace-center">
						<n-flex v-if="state.selectedID" justify="space-between" align="center" class="mb-12px"
							><strong>{{
								state.detail?.identity.display_name || `身份 #${state.selectedID}`
							}}</strong
							><n-button
								:loading="state.detailLoading"
								:disabled="state.writing || !available"
								@click="refresh"
								>刷新当前资料</n-button
							></n-flex
						>
						<n-spin :show="state.detailLoading || state.sectionLoading">
							<n-tabs v-if="state.detail" v-model:value="activePane" type="line" animated>
								<n-tab-pane name="timeline" tab="人工沟通时间线" display-directive="show"
									><timeline
										:rows="state.detail.timeline"
										:identity-i-d="state.detail.identity.id"
										:page="state.pages.timeline"
										:busy="busy"
										:write="session.write.bind(session)"
										@page="session.page('timeline', $event)"
								/></n-tab-pane>
								<n-tab-pane name="drafts" tab="未发送草稿" display-directive="show"
									><drafts
										:rows="state.detail.drafts"
										:identity="state.detail.identity"
										:page="state.pages.drafts"
										:busy="busy"
										:write="session.write.bind(session)"
										@page="session.page('drafts', $event)"
								/></n-tab-pane>
								<n-tab-pane name="cloud-send" tab="官方发送" display-directive="if"
									><cloud-send
										:identity="state.detail.identity"
										:drafts="state.detail.drafts.list"
										:busy="busy"
								/></n-tab-pane>
							</n-tabs>
							<n-card v-else
								><n-empty
									:description="
										state.selectedID
											? '详情暂不可用，请刷新当前资料'
											: '从左侧选择人工身份，或从已有候选公司新增身份'
									"
							/></n-card>
						</n-spin>
					</div>
					<n-space v-if="state.detail" vertical :size="16"
						><company-pane
							:detail="state.detail"
							:busy="busy"
							:write="session.write.bind(session)"
							@edit="edit"
							@refresh="refresh" /><tasks
							:rows="state.detail.tasks"
							:identity-i-d="state.detail.identity.id"
							:page="state.pages.tasks"
							:busy="busy"
							:write="session.write.bind(session)"
							@page="session.page('tasks', $event)"
					/></n-space>
					<n-card v-else title="公司与跟进"
						><n-empty description="选择身份后显示公司、渠道许可和待办"
					/></n-card>
				</div>
				<identity-editor
					v-model:show="editorOpen"
					:initial="editingDetail"
					:busy="busy"
					:write="session.write.bind(session)" />
			</n-tab-pane>
			<n-tab-pane name="cloud" tab="官方接口" display-directive="if">
				<n-space vertical :size="16"><cloud-settings /><cloud-inbox /></n-space>
			</n-tab-pane>
			<n-tab-pane name="acquisition" tab="AI获客与筛选" display-directive="show">
				<acquisition-view
					v-if="acquisitionOpened && capability.acquisitionEnabled"
					ref="acquisitionRef"
					@transfer="prepareTransfer">
					<template #assessment="{ entry }"
						><assessment-view
							v-if="aiCenter.aiEnabled"
							:key="`${entry.company_id}:${entry.company_version}:${entry.strategy_version}`"
							target-channel="whatsapp"
							:preselection="entry" /><n-alert v-else type="info"
							>AI 研判当前未启用或未配置。已保留公司选择，没有启动模型、抓取网页或发送。</n-alert
						></template
					>
				</acquisition-view>
				<n-alert v-else type="info">{{
					capability.state === 'loading'
						? '正在核对 WhatsApp 获客功能状态…'
						: 'WhatsApp AI获客与筛选模块当前关闭或暂不可用，未发起查询。'
				}}</n-alert>
			</n-tab-pane>
		</n-tabs>
		<transfer-dialog
			v-model:show="transferOpen"
			:selection="transferSelection"
			@transferred="transferred"
			@refresh="refreshAcquisition" />
	</div>
</template>
<script setup lang="ts">
import type { WhatsAppDetail } from '@/types/whatsapp'
import type { ChannelTransferSelection, TransferResult } from '@/types/whatsapp-acquisition'
import useWhatsAppStore from '@/store/modules/whatsapp'
import useAICenterStore from '@/store/modules/ai-center'
import AcquisitionView from './acquisition/index.vue'
import TransferDialog from './acquisition/TransferDialog.vue'
import AssessmentView from '@/views/ai-center/assessment/index.vue'
import { manualWorkspaceAvailable } from './state'
import { useWhatsAppWorkspace } from './use-workspace'
import IdentityList from './IdentityList.vue'
import IdentityEditor from './IdentityEditor.vue'
import Timeline from './Timeline.vue'
import Drafts from './Drafts.vue'
import CompanyPane from './CompanyPane.vue'
import Tasks from './Tasks.vue'
import CloudSettings from './cloud/CloudSettings.vue'
import CloudInbox from './cloud/CloudInbox.vue'
import CloudSend from './cloud/CloudSend.vue'
const { state, session } = useWhatsAppWorkspace()
const capability = useWhatsAppStore(),
	aiCenter = useAICenterStore()
const topPane = ref('workspace'),
	acquisitionOpened = ref(false)
const acquisitionRef = ref<{ refresh: () => Promise<void> } | null>(null)
const transferOpen = ref(false),
	transferSelection = shallowRef<ChannelTransferSelection | null>(null),
	transferNotice = ref('')
watch(topPane, value => {
	if (value === 'acquisition') acquisitionOpened.value = true
})
// Keep the selected pane when an acknowledged save refreshes and remounts detail.
const activePane = ref('timeline')
const available = computed(() => manualWorkspaceAvailable(state.value.metadata))
const busy = computed(
	() =>
		state.value.writing ||
		state.value.detailLoading ||
		state.value.sectionLoading ||
		!available.value
)
const editorOpen = ref(false),
	editingDetail = shallowRef<WhatsAppDetail | null>(null)
function create() {
	editingDetail.value = null
	editorOpen.value = true
}
function edit() {
	editingDetail.value = state.value.detail
	editorOpen.value = true
}
function refresh() {
	if (state.value.selectedID) session.select(state.value.selectedID)
}
function prepareTransfer(selection: ChannelTransferSelection) {
	transferSelection.value = selection
	transferOpen.value = true
}
async function transferred(result: TransferResult) {
	transferNotice.value = `已登记待确认人工身份 #${result.identity.id}；WhatsApp 许可未知，未平台核验，没有发送消息。`
	topPane.value = 'workspace'
	activePane.value = 'timeline'
	await session.metadata()
	await session.select(result.identity.id)
	await session.refreshList()
}
function refreshAcquisition() {
	transferSelection.value = null
	acquisitionRef.value?.refresh()
}
onMounted(() => session.metadata())
</script>
<style scoped>
.workspace-columns {
	display: grid;
	grid-template-columns: minmax(230px, 0.8fr) minmax(350px, 1.65fr) minmax(290px, 1fr);
	align-items: start;
	gap: 16px;
}
.workspace-center {
	min-width: 0;
}
.whatsapp-workspace :deep(.n-button:not(.n-button--text-type)),
.whatsapp-workspace :deep(.n-base-selection),
.whatsapp-workspace :deep(.n-input:not(.n-input--textarea)) {
	min-height: 44px;
}
@media (max-width: 1200px) {
	.workspace-columns {
		grid-template-columns: minmax(220px, 0.8fr) minmax(0, 1.5fr);
	}
	.workspace-columns > :last-child {
		grid-column: 1 / -1;
	}
}
@media (max-width: 760px) {
	.workspace-columns {
		grid-template-columns: minmax(0, 1fr);
	}
	.whatsapp-workspace {
		padding: 12px;
	}
}
</style>
