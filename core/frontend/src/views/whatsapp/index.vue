<template>
	<div class="p-24px whatsapp-workspace">
		<n-flex justify="space-between" align="center" class="mb-16px"
			><div>
				<h1 class="text-24px font-600 m-0">WhatsApp</h1>
				<p class="text-secondary">关联已有公司，记录人工沟通、准备草稿并安排跟进。</p>
			</div>
			<n-space
				><n-button :disabled="state.writing" @click="session.metadata()">刷新连接状态</n-button
				><n-button type="primary" :disabled="!available || state.writing" @click="create"
					>新增人工身份</n-button
				></n-space
			></n-flex
		>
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
					><strong>{{ state.detail?.identity.display_name || `身份 #${state.selectedID}` }}</strong
					><n-button
						:loading="state.detailLoading"
						:disabled="state.writing || !available"
						@click="refresh"
						>刷新当前资料</n-button
					></n-flex
				>
				<n-spin :show="state.detailLoading || state.sectionLoading">
					<n-tabs v-if="state.detail" v-model:value="activePane" type="line" animated>
						<n-tab-pane name="timeline" tab="人工沟通时间线"
							><timeline
								:rows="state.detail.timeline"
								:identity-i-d="state.detail.identity.id"
								:page="state.pages.timeline"
								:busy="busy"
								:write="session.write.bind(session)"
								@page="session.page('timeline', $event)"
						/></n-tab-pane>
						<n-tab-pane name="drafts" tab="未发送草稿"
							><drafts
								:rows="state.detail.drafts"
								:identity="state.detail.identity"
								:page="state.pages.drafts"
								:busy="busy"
								:write="session.write.bind(session)"
								@page="session.page('drafts', $event)"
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
	</div>
</template>
<script setup lang="ts">
import type { WhatsAppDetail } from '@/types/whatsapp'
import { manualWorkspaceAvailable } from './state'
import { useWhatsAppWorkspace } from './use-workspace'
import IdentityList from './IdentityList.vue'
import IdentityEditor from './IdentityEditor.vue'
import Timeline from './Timeline.vue'
import Drafts from './Drafts.vue'
import CompanyPane from './CompanyPane.vue'
import Tasks from './Tasks.vue'
const { state, session } = useWhatsAppWorkspace()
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
