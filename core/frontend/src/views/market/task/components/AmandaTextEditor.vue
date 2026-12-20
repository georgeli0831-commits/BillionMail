<template>
	<div class="letter-editor">
		<div class="tools">
			<strong>{{ selected ? '写给本批客户' : '先写一份共用草稿' }}</strong>
			<n-button size="small" :aria-expanded="choosing" :disabled="disabled" @click="choose">
				套用邮件模板
			</n-button>
		</div>
		<section v-if="choosing" ref="picker" class="template-picker" aria-label="选择邮件模板">
			<p>
				在 <router-link to="/mail-design">邮件设置</router-link> 制作图文模板，保留图片和按钮。 普通
				HTML 模板仅提取文字。
			</p>
			<p v-if="loading" role="status">正在打开模板…</p>
			<select
				v-else-if="templates.length"
				v-model.number="chosen"
				aria-label="选择已有邮件模板"
				:disabled="disabled">
				<option :value="0">选择一份模板</option>
				<option v-for="item in templates" :key="item.id" :value="item.id">
					{{ isDesignTemplate(item) ? '图文' : '文字' }} · {{ item.temp_name }}
				</option>
			</select>
			<p v-else-if="!failed">还没有模板。可以先写正文，再添加排版。</p>
			<p v-if="notFound && !chosen" role="status">找不到这份图文模板，请重新选择。</p>
			<p v-if="failed" role="status">模板暂时没有打开，可以直接写邮件。</p>
			<template v-if="proposal">
				<span role="status">模板预览，尚未套用。可点任一邮箱预览，确定后再套用。</span>
				<template v-if="!ownGreeting">
					<n-checkbox v-model:checked="addressCustomer" :disabled="disabled">按客户称呼</n-checkbox>
					<small>{{
						addressCustomer
							? '先用姓名，缺姓名用公司全名，两项都缺用 Hello。取消勾选可保留模板原文。'
							: '保留模板原文。勾选后将按每位客户生成称呼。'
					}}</small>
				</template>
				<small v-else>模板开头已有客户字段，按原文替换。</small>
				<strong>{{
					showFields(proposal.subject || subject) || '模板没有标题，请套用后补充'
				}}</strong>
				<small v-if="!proposal.subject && subject">模板没有标题，将沿用当前草稿的标题。</small>
				<template v-if="proposal.design">
					<DesignPreview :design="proposal.design" :body="showFields(proposal.body)" />
					<small>全批次共用此排版，外部图片在预览时可手动显示。</small>
				</template>
				<template v-else>
					<pre>{{ showFields(proposal.body) }}</pre>
					<small
						>{{ design ? '会移除现有排版。' : '' }}仅套用文字，不带图片、样式或隐藏链接。</small
					>
				</template>
				<small v-if="overrides">保留 {{ overrides }} 封独立文案的标题和正文。</small>
			</template>
			<p v-else-if="chosen" role="status">无法完整读取这份模板，请在邮件设置中核对或换一份。</p>
			<div class="tools">
				<n-button v-if="proposal" type="primary" :disabled="disabled" @click="accept">
					{{ subject || body ? '替换共用草稿' : '使用这份模板' }}
				</n-button>
				<n-button
					v-if="proposal?.design && (subject || body)"
					:disabled="disabled"
					@click="useLayout">
					仅套用排版
				</n-button>
				<n-button v-if="failed" :disabled="disabled" @click="load">重试</n-button>
				<n-button @click="close">取消</n-button>
			</div>
		</section>
		<div v-if="design && !choosing" class="applied-layout">
			<div class="tools">
				<strong>已套用图文排版</strong>
				<n-button size="small" :disabled="disabled" @click="removeLayout">移除排版</n-button>
			</div>
			<details>
				<summary>查看排版与共用正文</summary>
				<DesignPreview :design="design" :body="showFields(body)" />
			</details>
		</div>
		<p class="helper">
			点一下要填名字的位置，再点「联系人」或「公司」。没有姓名时自动用公司全名。
		</p>
		<div v-for="key in parts" :key="key" class="part">
			<div class="tools">
				<strong>{{ key === 'subject' ? '邮件标题' : '邮件正文' }}</strong>
				<div class="inserts">
					<button v-if="key === 'body'" type="button" :disabled="disabled" @click="greet">
						一键称呼
					</button>
					<button
						v-for="field in fields"
						:key="field"
						type="button"
						:disabled="disabled"
						:aria-label="
							(key === 'subject' ? '标题' : '正文') +
							'插入' +
							(field === 'contact' ? '联系人' : '公司')
						"
						@mousedown.prevent
						@click="insert(key, field)">
						{{ field === 'contact' ? '联系人' : '公司' }}
					</button>
				</div>
			</div>
			<input
				v-if="key === 'subject'"
				ref="headline"
				class="message-field"
				type="text"
				:value="showFields(subject)"
				maxlength="160"
				:disabled="disabled"
				autocomplete="off"
				aria-label="Amanda 邮件主题"
				placeholder="例如 Product details for …"
				@input="update('subject', $event)" />
			<textarea
				v-else
				ref="message"
				class="message-field"
				rows="7"
				:value="showFields(body)"
				:disabled="disabled"
				maxlength="32000"
				aria-label="Amanda 纯文本正文"
				placeholder="在这里写正文或修改 AI 草稿。签名和退订信息会自动加上。"
				@input="update('body', $event)"></textarea>
		</div>
		<div class="tools draft-tools">
			<n-button size="small" :disabled="disabled || !!chosen" @click="fillBasics"
				>补全标题和称呼</n-button
			>
			<n-button
				type="primary"
				secondary
				:loading="saving"
				:disabled="disabled || !!chosen || !(subject || body || design || bound)"
				@click="emit('save')"
				>保存草稿</n-button
			>
		</div>
		<small role="status" class="save-note">
			{{ chosen ? '选择的模板还没有套用。请先套用或取消，再保存草稿。' : saveNote }}
		</small>
		<p v-if="hint" role="status">{{ hint }}</p>
		<p v-if="Array.from(subject).length > 160 || bytes > 32000" role="alert">
			内容过长，请缩短标题或正文。
		</p>
	</div>
</template>
<script setup lang="ts">
import { computed, ref, nextTick, onBeforeUnmount, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import DesignPreview from '@/views/mail-design/DesignPreview.vue'
import { isDesignTemplate, readTemplate, type MailDesign } from '@/views/mail-design/design'
import { getTemplateAll } from '@/api/modules/market/template'
import { useUserStore } from '@/store'
import type { Template } from '../../template/interface'
import {
	labels,
	greeting,
	showFields,
	readFields,
	letterFromHTML,
	type Field,
	type Letter,
} from '../merge-copy'

const props = defineProps<{
	subject: string
	body: string
	design?: MailDesign
	disabled: boolean
	selected: number
	overrides: number
	bytes: number
	bound?: boolean
	saving?: boolean
	saveNote?: string
}>()
const emit = defineEmits<{
	save: []
	'update:subject': [text: string]
	'update:body': [text: string]
	'update:design': [value: MailDesign | undefined]
}>()
const router = useRouter()
const route = useRoute()
const picker = ref<HTMLElement>()
const notFound = ref(false)
let linkedId = 0
const user = useUserStore()
const headline = ref<HTMLInputElement[]>([])
const message = ref<HTMLTextAreaElement[]>([])
const parts = ['subject', 'body'] as const
const fields = ['contact', 'company'] as const
const hint = ref('')
const choosing = ref(false)
const loading = ref(false)
const failed = ref(false)
const templates = ref<Template[]>([])
const chosen = ref(0)
let revision = 0

function close() {
	revision++
	choosing.value = false
	loading.value = false
	templates.value = []
	chosen.value = 0
	notFound.value = false
	linkedId = 0
}
watch(() => user.login.token, close)
onBeforeUnmount(close)
// A link from the designer offers the saved template once. Never replace
// writing from this device or a restored draft until the owner applies it.
watch(
	[() => route.query.design, () => props.disabled],
	async ([id, disabled]) => {
		if (disabled || typeof id !== 'string' || !/^[1-9]\d*$/.test(id) || !Number.isSafeInteger(+id))
			return
		linkedId = Number(id)
		// Navigation cancels pending API reads, including the template list.
		await router.replace({ query: { ...route.query, design: undefined }, hash: route.hash })
		if (linkedId !== Number(id)) return
		choosing.value = true
		void load()
		void nextTick(() => picker.value?.scrollIntoView({ block: 'start' }))
	},
	{ immediate: true, flush: 'post' }
)
function choose() {
	if (props.disabled) return
	if (choosing.value) return close()
	choosing.value = true
	void load()
}
async function load() {
	if (loading.value || props.disabled || !user.isLogin) return
	const request = ++revision
	loading.value = true
	failed.value = false
	try {
		const result = await getTemplateAll()
		if (request !== revision) return
		if (!Array.isArray(result)) throw new Error()
		templates.value = result.filter(
			t =>
				Number.isSafeInteger(t?.id) &&
				t.id > 0 &&
				typeof t.html_content === 'string' &&
				t.html_content.trim()
		)
		if (linkedId) {
			const match = templates.value.find(t => t.id === linkedId && isDesignTemplate(t))
			chosen.value = match?.id ?? 0
			notFound.value = !match
			linkedId = 0
		}
	} catch {
		if (request === revision) failed.value = true
	} finally {
		if (request === revision) loading.value = false
	}
}
const templateLetter = computed<(Letter & { design?: MailDesign }) | undefined>(() => {
	const row = templates.value.find(t => t.id === chosen.value)
	if (!row) return
	try {
		if (isDesignTemplate(row)) return readTemplate(row)
		return letterFromHTML(row.subject || '', row.html_content)
	} catch {
		return
	}
})
const firstLineOf = (text: string) => text.trimStart().split(/\r?\n/, 1)[0].trim()
const hasOpeningField = (text: string) => /\{\{\s*(contact|company)\s*\}\}/i.test(firstLineOf(text))
const ownGreeting = computed(() => hasOpeningField(templateLetter.value?.body ?? ''))
// Do not guess whether a sentence, a name or an unfamiliar language is a salutation.
const genericGreeting = computed(() =>
	/^(?:hi|hello|dear)(?:[ \t]+(?:there|all|everyone|team|friend|friends|customer|customers|valued customer|partner|partners|sir|madam|sir(?:\s*\/\s*| or | and )madam))?[,，!！:]?$/i.test(
		firstLineOf(templateLetter.value?.body ?? '')
	)
)
const addressCustomer = ref(false)
watch(
	templateLetter,
	() => {
		addressCustomer.value = genericGreeting.value
	},
	{ flush: 'sync' }
)
const proposal = computed(() => {
	const letter = templateLetter.value
	if (!letter || !addressCustomer.value || ownGreeting.value) return letter
	const text = genericGreeting.value
		? 'Dear {{contact}},\n\n' +
			letter.body
				.trimStart()
				.replace(/^[^\n]*(?:\n|$)/, '')
				.trimStart()
		: greeting(letter.body)
	return { ...letter, body: text }
})
function accept() {
	if (!proposal.value || props.disabled) return
	if (proposal.value.subject) emit('update:subject', proposal.value.subject)
	emit('update:body', proposal.value.body)
	emit('update:design', proposal.value.design)
	hint.value = '已套用模板，你可以直接修改标题和正文。'
	close()
}
function useLayout() {
	if (props.disabled || !proposal.value?.design) return
	emit('update:design', proposal.value.design)
	hint.value = '已套用排版，标题和正文保持不变。'
	close()
}
function removeLayout() {
	if (props.disabled) return
	emit('update:design', undefined)
	hint.value = '已移除排版，保留标题和正文。'
}
function update(key: keyof Letter, e: Event) {
	if (props.disabled) return
	const input = e.target as HTMLInputElement | HTMLTextAreaElement
	const text = readFields(input.value)
	if (key === 'subject') emit('update:subject', text)
	else emit('update:body', text)
	hint.value = ''
}
function insert(key: keyof Letter, field: Field) {
	const target = key === 'subject' ? headline.value[0] : message.value[0]
	if (!target || props.disabled) return
	const token = labels[field]
	const before = target.value
	let start = target.selectionStart ?? before.length
	let end = target.selectionEnd ?? start
	// Treat a field label as a single unit even on a narrow touch selection.
	for (const match of before.matchAll(/【(?:联系人|公司)】/gu)) {
		const l = match.index!,
			r = l + match[0].length
		if (start > l && start < r) start = l
		if (end > l && end < r) end = r
	}
	const text = readFields(before.slice(0, start) + token + before.slice(end))
	if (
		(key === 'subject' && Array.from(text).length > 160) ||
		new TextEncoder().encode(text).length > 32000
	) {
		hint.value = '内容过长，请先缩短再插入。'
		return
	}
	if (key === 'subject') emit('update:subject', text)
	else emit('update:body', text)
	hint.value = ''
	void nextTick(() => {
		target.focus()
		target.setSelectionRange(start + token.length, start + token.length)
	})
}
// A candidate remains a preview until the owner explicitly accepts it.
defineExpose({ proposal, chosen, accept })
function fillBasics() {
	if (props.disabled || chosen.value) return
	if (!props.subject.trim()) emit('update:subject', 'A quick question for {{company}}')
	if (hasOpeningField(props.body)) {
		hint.value = '已保留原有称呼，点收件人旁的「预览」查看效果。'
		return
	}
	greet()
}
function greet() {
	if (props.disabled) return
	const text = greeting(props.body)
	if (new TextEncoder().encode(text).length > 32000) {
		hint.value = '正文过长，请先缩短再添加称呼。'
		return
	}
	emit('update:body', text)
	hint.value = '按联系人称呼。缺姓名时称呼公司全名，两项都缺时用 Hello。'
}
</script>
<style scoped>
.letter-editor,
.template-picker,
.part {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 10px;
	min-width: 0;
}
.letter-editor {
	margin: 14px 0 18px;
}
.template-picker {
	scroll-margin-top: 90px;
}
.template-picker a,
.applied-layout summary {
	color: var(--color-primary-hover-1);
	text-decoration: underline;
	cursor: pointer;
}
.applied-layout summary {
	padding-top: 8px;
}
.template-picker,
.applied-layout {
	padding: 14px;
	background: var(--color-bg-2);
	border-radius: 8px;
}
.save-note,
.helper,
.template-picker p {
	color: var(--color-text-2);
	line-height: 1.55;
}
.tools,
.inserts {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 6px;
}
.tools {
	justify-content: space-between;
}
.inserts button {
	border: 1px solid var(--color-border-1, #ddd);
	background: var(--color-bg-1);
	border-radius: 6px;
	color: var(--color-primary-hover-1);
	padding: 5px 10px;
	min-height: 32px;
	font: inherit;
	cursor: pointer;
}
.inserts button:disabled {
	opacity: 0.5;
	cursor: default;
}
.message-field,
select {
	box-sizing: border-box;
	border: 1px solid var(--color-border-1, #d6dce2);
	background: var(--color-bg-1);
	border-radius: 6px;
	line-height: 1.6;
	padding: 9px 12px;
	color: inherit;
	width: 100%;
	min-width: 0;
	font-size: 14px;
}
.message-field:focus,
select:focus {
	outline: 2px solid var(--color-primary-1);
	outline-offset: 1px;
}
textarea {
	resize: vertical;
}
pre {
	white-space: pre-wrap;
	overflow-wrap: anywhere;
	font: inherit;
	line-height: 1.6;
	max-height: 230px;
	overflow: auto;
}
@media (max-width: 768px) {
	.message-field,
	select {
		font-size: 16px;
	}
	.inserts button {
		min-height: 40px;
	}
	.part .tools {
		gap: 8px;
	}
}
</style>
