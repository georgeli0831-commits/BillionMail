<template>
	<n-card title="新建邮件" class="compose-workspace">
		<template #header-extra>
			<n-flex class="compose-actions" size="small" align="center">
				<n-button
					size="small"
					type="primary"
					:disabled="!canLeave()"
					@click="router.push('/mail-drafts')"
					>{{ $t('layout.menu.mailDrafts') }}</n-button
				>
				<n-button
					v-if="mode === 'amanda'"
					size="small"
					:disabled="!canLeave() || !amandaComposer?.historyReady"
					@click="amandaComposer?.showHistory()"
					>发送记录</n-button
				>
				<n-button v-else size="small" :disabled="!canLeave()" @click="router.push('/market/task')"
					>发送记录</n-button
				>
				<n-button
					size="small"
					secondary
					type="primary"
					:disabled="!canLeave()"
					@click="router.push('/mail-replies')"
					>邮件回复</n-button
				>
			</n-flex>
		</template>
		<n-alert v-if="loadError && mode !== 'amanda'" class="mb-16px" type="warning" role="alert">
			{{ loadError }}
			<n-button text type="primary" :disabled="busy" @click="load">重试</n-button>
		</n-alert>
		<n-tabs v-model:value="mode" type="line" :on-before-leave="canLeave">
			<n-tab-pane name="amanda" tab="Amanda · 批量直发" display-directive="show:lazy">
				<AmandaEntry v-slot="{ initialStatus }" :can-restore="!initialized">
					<bulk-composer
						ref="amandaComposer"
						amanda
						:initial-status="initialStatus"
						:inactive="mode !== 'amanda'"
						@busy="amandaBusy = $event" />
				</AmandaEntry>
			</n-tab-pane>
			<n-tab-pane name="single" tab="单发测试" display-directive="show:lazy">
				<ComposeDraft
					v-if="!route.query.task_id && !route.query.chat_id"
					channel="single"
					:subject="subject"
					:body="draftBody"
					:mode="bodyMode"
					:name="draftName"
					:template-id="templateId"
					:include-logo="includeBrandLogo"
					:frozen="!!prepared || sent"
					@restore="
						value => {
							templateId = value.template_id || null
							bodyMode = value.body_mode
							draftBody = value.body
							draftName = value.name
							includeBrandLogo = value.include_logo
							subject = value.subject
						}
					" />
				<QuickGroups
					v-if="mode === 'single'"
					ref="quickGroups"
					:disabled="groupsDisabled"
					@choose="id => manager?.openGroup(id)"
					@edit="id => manager?.openGroup(id)"
					@manage="manager?.open()" />
				<n-flex align="center" class="mb-12px">
					<GroupManager
						ref="manager"
						:recipients="[]"
						:disabled="groupsDisabled"
						allow-pick
						@pick="pickTestRecipient"
						@changed="groupsChanged" />
					<span class="text-secondary">单发测试只选一个邮箱，确认填入后仍需预览。</span>
				</n-flex>
				<n-alert v-if="pendingRecipient" type="info" class="mb-12px" role="status">
					<p>
						分组所选 · <bdi>{{ pendingRecipient }}</bdi>
					</p>
					<p v-if="recipient.trim()">
						当前收件人 · <bdi>{{ recipient.trim() }}</bdi>
					</p>
					<n-flex class="mt-8px">
						<n-button size="small" :disabled="groupsDisabled" @click="clearPick">取消</n-button>
						<n-button size="small" type="primary" :disabled="groupsDisabled" @click="fillRecipient">
							{{ recipient.trim() ? '替换收件人' : '填入收件人' }}
						</n-button>
					</n-flex>
				</n-alert>
				<n-alert v-else-if="pickError" type="warning" class="mb-12px" role="alert">{{
					pickError
				}}</n-alert>
				<n-grid
					class="single-compose-grid"
					cols="1 m:2"
					responsive="screen"
					:x-gap="24"
					:y-gap="16">
					<n-gi>
						<n-form label-placement="top" :disabled="busy">
							<n-form-item label="发件身份">
								<n-select
									v-model:value="sender"
									:options="senderOptions"
									placeholder="选择已确认的发件身份" />
							</n-form-item>
							<n-button
								v-if="!senderOptions.length"
								text
								type="primary"
								class="mb-16px"
								@click="router.push('/settings/mail-provider')">
								配置 HTTPS 发件身份
							</n-button>
							<n-form-item label="收件人">
								<n-input
									v-model:value="recipient"
									placeholder="手动输入一个测试邮箱"
									:maxlength="254" />
							</n-form-item>
							<n-form-item label="邮件主题">
								<n-input
									v-model:value="subject"
									:maxlength="200"
									placeholder="已有模板会带入主题，可修改" />
							</n-form-item>
							<n-form-item label="正文方式">
								<n-radio-group v-model:value="bodyMode">
									<n-radio value="template">已有模板</n-radio>
									<n-radio value="plain">手写正文</n-radio>
									<n-radio value="html">HTML</n-radio>
								</n-radio-group>
							</n-form-item>
							<n-form-item v-if="bodyMode === 'template'" label="邮件模板">
								<div class="flex flex-1 gap-8px">
									<n-select
										v-model:value="templateId"
										:options="templateOptions"
										filterable
										placeholder="选择 HTML、模块或 AI 模板" />
									<n-button text type="primary" @click="router.push('/template')"
										>编辑模板</n-button
									>
								</div>
							</n-form-item>
							<template v-else>
								<n-form-item label="模板名称">
									<n-input v-model:value="draftName" :maxlength="80" />
								</n-form-item>
								<n-form-item :label="bodyMode === 'plain' ? '手写正文' : 'HTML 正文'">
									<n-input
										v-model:value="draftBody"
										type="textarea"
										:autosize="{ minRows: 5, maxRows: 12 }"
										:maxlength="150000" />
								</n-form-item>
								<n-checkbox v-model:checked="includeBrandLogo" :disabled="busy"
									>插入品牌 Logo</n-checkbox
								>
								<n-button
									class="mb-16px ml-12px"
									:disabled="busy || !draftName.trim() || !draftBody.trim()"
									@click="saveBody">
									保存正文为模板
								</n-button>
							</template>
						</n-form>
						<n-alert
							v-if="message"
							class="mb-16px"
							:type="sent ? 'success' : 'warning'"
							role="status"
							>{{ message }}</n-alert
						>
						<n-button v-if="!prepared" type="primary" :disabled="!canPreview" @click="prepare"
							>预览单发</n-button
						>
						<n-popconfirm v-else @positive-click="send">
							<template #trigger>
								<n-button type="primary" :loading="busy" :disabled="busy || sent">
									{{ attempted ? '核对同一封测试' : '确认发送测试邮件' }}
								</n-button>
							</template>
							发送目标：{{ prepared.recipient }}。重试会沿用同一个请求编号。
						</n-popconfirm>
					</n-gi>
					<n-gi>
						<n-card title="邮件预览" size="small">
							<template v-if="prepared">
								<p>发件人 {{ prepared.senderLabel }}</p>
								<p>收件人 {{ prepared.recipient }}</p>
								<p class="mb-12px">主题 {{ prepared.subject }}</p>
								<bt-preview :value="prepared.content" height="420" />
							</template>
							<p v-else class="text-secondary">填写信息后，点「预览单发」查看邮件。</p>
						</n-card>
					</n-gi>
				</n-grid>
			</n-tab-pane>
			<n-tab-pane name="test-batch" tab="批量测试" display-directive="show:lazy">
				<batch-test-compose
					:sender-options="senderOptions"
					:default-sender="sender"
					:templates="templates"
					@busy="testBatchBusy = $event" />
			</n-tab-pane>
			<n-tab-pane name="bulk" tab="Resend · 群发营销" display-directive="show:lazy">
				<bulk-composer @busy="bulkBusy = $event" />
			</n-tab-pane>
			<n-tab-pane v-if="abEnabled" name="ab" tab="A/B 投递测试" display-directive="show:lazy">
				<a-b-mail-experiment
					:sender="sender"
					:sender-label="currentSender?.label || ''"
					:postal-address="postalAddress"
					:templates="templates"
					@busy="abBusy = $event" />
			</n-tab-pane>
		</n-tabs>
	</n-card>
</template>

<script setup lang="ts">
import ComposeDraft from './ComposeDraft.vue'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getABMailStatus } from '@/api/modules/ab-mail-experiment'
import { getMailProviderSettings } from '@/api/modules/mail-provider'
import { getTaskDetails, sendTestEmail } from '@/api/modules/market/task'
import { addTemplate, getTemplateAll } from '@/api/modules/market/template'
import { useGlobalStore, useUserStore } from '@/store'
import GroupManager from '@/views/mail-groups/GroupManager.vue'
import QuickGroups from '@/views/mail-groups/QuickGroups.vue'
import { recipientAddress } from '../sheet-recipients'
import type { Template } from '../../template/interface'
import { selectSender, senderChoices, templateSubject } from '../compose-defaults'
import BulkComposer from './BulkComposer.vue'
import AmandaEntry from './AmandaEntry.vue'
import BatchTestCompose from './BatchTestCompose.vue'
import ABMailExperiment from './ABMailExperiment.vue'

const emit = defineEmits<{ legacy: [] }>()
const router = useRouter()
const route = useRoute()
const globalStore = useGlobalStore()
const mode = ref(['bulk', 'amanda'].includes(String(route.query.mode)) ? 'amanda' : 'single')
const amandaComposer = ref<InstanceType<typeof BulkComposer>>()
const amandaBusy = ref(false)
function canLeave() {
	return !(busy.value || bulkBusy.value || amandaBusy.value || testBatchBusy.value || abBusy.value)
}
const bulkBusy = ref(false)
const testBatchBusy = ref(false)
const abBusy = ref(false)
const abEnabled = ref(false)
const postalAddress = ref('')
const bodyMode = ref<'template' | 'plain' | 'html'>('template')
const sender = ref<string | null>(null)
const senderOptions = ref<{ label: string; value: string }[]>([])
const templates = ref<Template[]>([])
const templateId = ref<number | null>(null)
const recipient = ref('')
const subject = ref('')
const draftBody = ref('')
const draftName = ref('')
const includeBrandLogo = ref(false)
const brandLogoURL = 'https://okwhipwholesale.com/apple-touch-icon.png'
const busy = ref(false)
const sent = ref(false)
const attempted = ref(false)
const message = ref('')
const loadError = ref('')
const requestIds = new Map<string, string>()
const prepared = ref<{
	addresser: string
	senderLabel: string
	recipient: string
	subject: string
	template_id: number
	template_sha256: string
	content: string
	request_id: string
} | null>(null)
const templateOptions = computed(() =>
	templates.value.map(item => ({
		label: `${['HTML', '模块', 'AI'][item.add_type] ?? '邮件'} · ${item.temp_name}`,
		value: item.id,
	}))
)
const currentTemplate = computed(() => templates.value.find(item => item.id === templateId.value))
const currentSender = computed(() => senderOptions.value.find(item => item.value === sender.value))
const validRecipient = computed(() =>
	/^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/u.test(recipient.value.trim())
)
const user = useUserStore()
const manager = ref<InstanceType<typeof GroupManager>>()
const quickGroups = ref<InstanceType<typeof QuickGroups>>()
const pendingRecipient = ref('')
const pickError = ref('')
const groupsDisabled = computed(() => mode.value !== 'single' || busy.value || !!prepared.value)
function clearPick() {
	pendingRecipient.value = pickError.value = ''
}
function groupsChanged() {
	clearPick()
	void quickGroups.value?.refresh()
}
function pickTestRecipient(addresses: string[]) {
	if (groupsDisabled.value) return
	clearPick()
	if (addresses.length !== 1) {
		pickError.value = '单发测试只能选一个邮箱。多人请切换到 Amanda · 批量直发后重新选择。'
		return
	}
	const address = recipientAddress(addresses[0])
	if (!address || address.length > 254 || !address.split('@')[1]?.includes('.')) {
		pickError.value = '请选择有效的测试邮箱。'
		return
	}
	pendingRecipient.value = address
}
function fillRecipient() {
	if (groupsDisabled.value || !pendingRecipient.value) return
	recipient.value = pendingRecipient.value
	clearPick()
}
watch([mode, recipient, () => user.login.token, () => user.isLogin], clearPick, { flush: 'sync' })
const canPreview = computed(
	() =>
		!pendingRecipient.value &&
		bodyMode.value === 'template' &&
		!!currentTemplate.value?.html_content &&
		!!currentSender.value &&
		validRecipient.value &&
		!!subject.value.trim() &&
		!busy.value
)

watch(
	currentTemplate,
	(next, previous) => {
		if (!subject.value.trim() || subject.value === templateSubject(previous))
			subject.value = templateSubject(next)
	},
	{ flush: 'sync' }
)

watch(
	[sender, recipient, subject, templateId, bodyMode, draftBody],
	() => {
		prepared.value = null
		message.value = ''
		sent.value = false
		attempted.value = false
	},
	{ flush: 'sync' }
)

async function load() {
	if (busy.value) return
	busy.value = true
	loadError.value = ''
	try {
		const settings = await getMailProviderSettings()
		if (mode.value === 'single' && settings.delivery_enabled && !settings.enabled) {
			emit('legacy')
			return
		}
		senderOptions.value =
			settings.ready && (settings.https_permitted || settings.delivery_enabled)
				? senderChoices(settings)
				: []
		const result = await getTemplateAll()
		templates.value = Array.isArray(result) ? result : []
		const aiTemplate =
			route.query.chat_id && templates.value.find(item => item.chat_id === route.query.chat_id)
		const sourceId = Number(route.query.task_id)
		if (Number.isSafeInteger(sourceId) && sourceId > 0) {
			const source = await getTaskDetails({ id: sourceId })
			if (typeof source?.subject === 'string') subject.value = source.subject
			if (templates.value.some(item => item.id === source?.template_id))
				templateId.value = source.template_id
			if (senderOptions.value.some(item => item.value === source?.addresser))
				sender.value = source.addresser
		}
		if (aiTemplate) {
			if (!aiTemplate.subject?.trim()) subject.value ||= globalStore.temp_subject
			templateId.value = aiTemplate.id
		}
		sender.value = selectSender(senderOptions.value, sender.value, settings.default_sender_email)
		postalAddress.value = settings.postal_address || ''
		const abStatus = await getABMailStatus().catch(() => undefined)
		abEnabled.value = abStatus?.enabled ?? false
		if (route.query.mode === 'ab') {
			if (abEnabled.value) mode.value = 'ab'
			else
				loadError.value = abStatus
					? '当前未启用五址测试，请核对后台设置。'
					: '无法核对五址测试状态，请确认管理员权限后重试。'
		}
	} catch {
		loadError.value = '无法读取发件设置或模板，请稍后重试。'
	} finally {
		busy.value = false
	}
}

async function saveBody() {
	if (busy.value || !draftName.value.trim() || !draftBody.value.trim()) return
	const name = draftName.value.trim()
	const body = draftBody.value
	const escaped = body.replace(
		/[&<>"']/g,
		char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char] ?? char
	)
	const content =
		bodyMode.value === 'plain' ? `<p>${escaped.replace(/\r\n?|\n/g, '<br>')}</p>` : body
	const logo = `<p><img src="${brandLogoURL}" width="64" height="64" alt="OK Whip"></p>`
	const html =
		includeBrandLogo.value && !content.includes(brandLogoURL)
			? /<body[^>]*>/i.test(content)
				? content.replace(/<body[^>]*>/i, match => `${match}${logo}`)
				: `${logo}${content}`
			: content
	busy.value = true
	message.value = ''
	try {
		const defaultSubject = subject.value.trim()
		const result = await addTemplate({
			temp_name: name,
			subject: defaultSubject,
			html_content: html,
			add_type: 0,
			drag_data: '',
		})
		if (!Number.isSafeInteger(result?.id) || result.id < 1) throw new Error('Missing template ID')
		templates.value.push({
			id: result.id,
			temp_name: name,
			subject: defaultSubject,
			html_content: html,
			add_type: 0,
			drag_data: '',
			create_time: 0,
			update_time: 0,
		})
		templateId.value = result.id
		bodyMode.value = 'template'
	} catch {
		message.value = '正文未确认保存，请在模板列表核对后重试。'
	} finally {
		busy.value = false
	}
}

async function prepare() {
	const template = currentTemplate.value
	const identity = currentSender.value
	if (!canPreview.value || !template || !identity) return
	busy.value = true
	message.value = ''
	try {
		const bytes = new TextEncoder().encode(template.html_content)
		const digest = await crypto.subtle.digest('SHA-256', bytes)
		const template_sha256 = Array.from(new Uint8Array(digest), byte =>
			byte.toString(16).padStart(2, '0')
		).join('')
		const fields = {
			addresser: identity.value,
			recipient: recipient.value.trim(),
			subject: subject.value.trim(),
			template_id: template.id,
			template_sha256,
		}
		const key = JSON.stringify(fields)
		const oldId = requestIds.get(key)
		const request_id = oldId ?? crypto.randomUUID()
		requestIds.set(key, request_id)
		attempted.value = !!oldId
		prepared.value = {
			...fields,
			senderLabel: identity.label,
			content: template.html_content,
			request_id,
		}
	} catch {
		message.value = '暂时无法生成预览，请刷新后重试。'
	} finally {
		busy.value = false
	}
}

async function send() {
	const preview = prepared.value
	if (!preview || busy.value || sent.value) return
	busy.value = true
	attempted.value = true
	message.value = ''
	try {
		await sendTestEmail({
			addresser: preview.addresser,
			recipient: preview.recipient,
			subject: preview.subject,
			template_id: preview.template_id,
			template_sha256: preview.template_sha256,
			request_id: preview.request_id,
			require_identity: true,
		})
		sent.value = true
		message.value = '测试邮件已提交发送，请核对收件箱。'
	} catch {
		message.value = '发送结果未确认。请先核对提示、邮件日志或收件箱。'
	} finally {
		busy.value = false
	}
}

// Open Amanda without a Resend settings, template or delivery dependency.
const initialized = ref(false)
function initializeOtherChannels() {
	if (initialized.value || mode.value === 'amanda') return
	initialized.value = true
	void load()
}
onMounted(initializeOtherChannels)
watch(mode, initializeOtherChannels, { flush: 'sync' })
</script>

<style scoped>
@media (max-width: 640px) {
	.compose-workspace > :deep(.n-card-header) {
		flex-wrap: wrap;
		gap: 10px;
	}
	.compose-workspace > :deep(.n-card-header .n-card-header__main) {
		flex-basis: 100%;
	}
	.compose-workspace > :deep(.n-card-header .n-card-header__extra) {
		margin: 0;
		max-width: 100%;
	}
	.compose-actions :deep(.n-button) {
		min-height: 36px;
		padding-inline: 10px;
	}
}
</style>
