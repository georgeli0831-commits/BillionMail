<template>
	<div class="letter-editor">
		<div class="tools">
			<strong>{{ selected ? '写给本批客户' : '先写一份共用草稿' }}</strong>
			<n-button size="small" :aria-expanded="choosing" :disabled="disabled" @click="choose">
				套用邮件模板
			</n-button>
		</div>
		<section v-if="choosing" class="template-picker" aria-label="选择邮件模板">
			<p>
				从 HTML 模板提取文字。Amanda 发送纯文字，不带图片、排版或隐藏的链接地址。请先核对下方内容。
			</p>
			<p v-if="loading" role="status">正在打开模板…</p>
			<select
				v-else-if="templates.length"
				v-model.number="chosen"
				aria-label="选择已有邮件模板"
				:disabled="disabled">
				<option :value="0">选择一份模板</option>
				<option v-for="item in templates" :key="item.id" :value="item.id">
					{{ item.temp_name }}
				</option>
			</select>
			<p v-else-if="!failed">还没有可用模板。可在「模板」页新建，或直接在这里写。</p>
			<p v-if="failed" role="status">模板暂时没有打开，可以直接写邮件。</p>
			<template v-if="proposal">
				<strong>{{ showFields(proposal.subject) || '使用当前标题' }}</strong>
				<pre>{{ showFields(proposal.body) }}</pre>
				<small v-if="overrides">已单独修改的 {{ overrides }} 封保持不变。</small>
			</template>
			<p v-else-if="chosen" role="status">模板内容为空或过长，请换一份模板。</p>
			<div class="tools">
				<n-button v-if="proposal" type="primary" :disabled="disabled" @click="accept">
					{{ subject || body ? '替换共用草稿' : '使用这份模板' }}
				</n-button>
				<n-button v-if="failed" :disabled="disabled" @click="load">重试</n-button>
				<n-button @click="close">取消</n-button>
			</div>
		</section>
		<p class="helper">
			点一下要填名字的位置，再点「联系人」或「公司」。名单里的每个人都会看到自己的内容。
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
		<p v-if="hint" role="status">{{ hint }}</p>
		<p v-if="Array.from(subject).length > 160 || bytes > 32000" role="alert">
			内容过长，请缩短标题或正文。
		</p>
	</div>
</template>
<script setup lang="ts">
import { computed, ref, nextTick, onBeforeUnmount, watch } from 'vue'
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
	disabled: boolean
	selected: number
	overrides: number
	bytes: number
}>()
const emit = defineEmits<{ 'update:subject': [text: string]; 'update:body': [text: string] }>()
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
}
watch(() => user.login.token, close)
onBeforeUnmount(close)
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
	} catch {
		if (request === revision) failed.value = true
	} finally {
		if (request === revision) loading.value = false
	}
}
const proposal = computed<Letter | undefined>(() => {
	const row = templates.value.find(t => t.id === chosen.value)
	if (!row) return
	try {
		return letterFromHTML(row.subject || '', row.html_content)
	} catch {
		return
	}
})
function accept() {
	if (!proposal.value || props.disabled) return
	if (proposal.value.subject) emit('update:subject', proposal.value.subject)
	emit('update:body', proposal.value.body)
	hint.value = '已套用模板，你可以直接修改标题和正文。'
	close()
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
function greet() {
	if (props.disabled) return
	const text = greeting(props.body)
	if (new TextEncoder().encode(text).length > 32000) {
		hint.value = '正文过长，请先缩短再添加称呼。'
		return
	}
	emit('update:body', text)
	hint.value = '按联系人称呼。缺姓名时称呼公司团队，两项都缺时用 Hello。'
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
	padding: 14px;
	background: var(--color-bg-2);
	border-radius: 8px;
}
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
