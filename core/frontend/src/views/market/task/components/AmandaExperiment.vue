<template>
	<section class="experiment" aria-label="邮件分版与文案检查">
		<n-flex align="center">
			<strong>A/B 测试</strong>
			<template v-if="!modelValue && !editing">
				<n-button size="small" :disabled="disabled || !!hold" @click="edit"
					>试试不同标题或正文</n-button
				>
				<small>{{ hold || '随机分成 2 至 4 版，每人只收一版。' }}</small>
			</template>
			<n-button v-else size="small" :disabled="disabled" @click="leave"
				>退出分版，保留原稿</n-button
			>
		</n-flex>
		<template v-if="editing">
			<p>A 版沿用当前邮件。其他版本可只改标题或正文，留空的部分沿用 A 版，图文排版共用。</p>
			<n-flex align="center">
				<span>分几版</span>
				<n-button
					v-for="size in [2, 3, 4]"
					:key="size"
					size="small"
					:type="count === size ? 'primary' : 'default'"
					:aria-pressed="count === size"
					:disabled="disabled || copies.length < size"
					@click="setCount(size)"
					>{{ size }} 版</n-button
				>
			</n-flex>
			<fieldset
				v-for="(draft, index) in drafts.slice(0, count - 1)"
				:key="index"
				:disabled="disabled">
				<legend>{{ versionNames[index + 1] }} 版</legend>
				<label
					>标题
					<input
						v-model="draft.subject"
						maxlength="160"
						placeholder="留空沿用原标题"
						@focus="focusField(index, $event)"
						@input="problem = ''" />
				</label>
				<label
					>正文
					<textarea
						v-model="draft.body"
						rows="3"
						maxlength="32000"
						placeholder="留空沿用原正文"
						@focus="focusField(index, $event)"
						@input="problem = ''"></textarea>
				</label>
				<n-flex align="center">
					<small>先点要插入的位置</small>
					<n-button
						v-for="label in ['【联系人】', '【公司】']"
						:key="label"
						size="small"
						:disabled="disabled"
						@mousedown.prevent
						@click="insert(index, label)"
						>{{ label }}</n-button
					>
				</n-flex>
			</fieldset>
			<n-button type="primary" :disabled="disabled" @click="assign">随机分配并查看</n-button>
			<small>分版只用于本次审核。原稿仍保留，重新打开草稿后需要重新分配。</small>
		</template>
		<template v-else-if="modelValue">
			<n-flex align="center">
				<strong>{{ split }}</strong>
				<n-button size="small" :disabled="disabled" @click="assign">重新分配</n-button>
				<n-button size="small" :disabled="disabled" @click="edit">修改分版文案</n-button>
			</n-flex>
			<small>每人只分到一版。需要逐人修改时先退出分版，原稿会保留。</small>
			<select v-model.number="indexToShow" aria-label="查看分版邮件">
				<option v-for="(copy, i) in modelValue.copies" :key="copy.recipient" :value="i">
					{{ i + 1 }} · {{ modelValue.variants[i] }} 版 · {{ copy.recipient }}
				</option>
			</select>
			<details v-if="sample">
				<summary>{{ modelValue.variants[indexToShow] }} 版 · {{ sample.subject }}</summary>
				<pre>{{ sample.body }}</pre>
			</details>
		</template>
		<p v-if="problem" role="alert">{{ problem }}</p>
		<details v-if="hasText" class="risk" :open="!!(findings.length || language.hits.length)">
			<summary>
				本地文案检查 · 规则 {{ findings.length }} 项 · 本地 AI {{ language.hits.length }} 项
				{{ language.partial ? '（AI 仅检查了部分文字）' : '' }}
			</summary>
			<ul v-if="findings.length">
				<li v-for="item in findings" :key="item.category">
					<strong>规则 · {{ item.category }} · {{ item.example }}</strong>
					<span v-if="item.count > 1">（共 {{ item.count }} 处）</span>
					<p>{{ item.help }}</p>
				</li>
			</ul>
			<ul v-if="language.hits.length" class="model-findings">
				<li v-for="item in language.hits" :key="item.category">
					<strong>本地 AI · {{ item.category }}</strong>
					<p>{{ item.example }}</p>
					<p>{{ item.help }}</p>
					<small>相似的模拟例句 · {{ item.similar }}</small>
				</li>
			</ul>
			<small>
				{{ editing ? '当前只检查 A 版，分配后检查所有版本。' : '' }}
				仅在浏览器检查文字，不上传给外部 AI。小模型根据少量中英文模拟例句判断语气，可能误判或漏报。
				每类只展示一例。请人工核对图片、资质和最终内容。
				{{
					footer === undefined
						? '预览时请核对食品用途、21+、禁吸入和退订说明。'
						: '已检查预览页脚。'
				}}
			</small>
		</details>
	</section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { MailDesign } from '@/views/mail-design/design'
import type { PersonalCopy } from '../amanda'
import { classifyDrafts } from '../amanda-copy-classifier'
import {
	buildExperiment,
	inspectCopy,
	versionNames,
	type AmandaExperimentPlan,
} from '../amanda-experiment'

const props = defineProps<{
	modelValue?: AmandaExperimentPlan
	copies: PersonalCopy[]
	personFor: Parameters<typeof buildExperiment>[2]
	design?: MailDesign
	footer?: string
	hasEdits: boolean
	disabled: boolean
}>()
const emit = defineEmits<{
	'update:modelValue': [plan: AmandaExperimentPlan | undefined]
	pending: [value: boolean]
}>()
const count = ref(2)
const editing = ref(false)
const indexToShow = ref(0)
const problem = ref('')
const drafts = ref(versionNames.slice(1).map(() => ({ subject: '', body: '' })))
const hold = computed(() => {
	if (props.hasEdits) return '已保留逐人修改。如需分版，请先自行恢复所选客户的共用文案。'
	if (props.copies.length < 2) return '至少勾选 2 位收件人。'
	if (props.copies.some(copy => !copy.subject.trim() || !copy.body.trim()))
		return '请先填写原稿的标题和正文。'
	return ''
})
const sample = computed(() => props.modelValue?.copies[indexToShow.value])
const split = computed(() => {
	const labels = props.modelValue?.variants ?? []
	return versionNames
		.filter(name => labels.includes(name))
		.map(name => name + ' 版 ' + labels.filter(v => v === name).length + ' 人')
		.join(' · ')
})
const hasText = computed(
	() => props.copies.some(row => row.subject.trim() || row.body.trim()) || !!props.footer
)
const findings = computed(() =>
	inspectCopy(
		props.modelValue?.copies ?? props.copies,
		props.design,
		props.footer,
		props.modelValue?.variants
	)
)
const language = computed(() =>
	classifyDrafts(props.modelValue?.copies ?? props.copies, props.design, props.modelValue?.variants)
)

const targets = new Map<number, HTMLInputElement | HTMLTextAreaElement>()
function setCount(size: number) {
	count.value = size
	problem.value = ''
}
function focusField(index: number, event: FocusEvent) {
	targets.set(index, event.target as HTMLInputElement | HTMLTextAreaElement)
}
function insert(index: number, label: string) {
	if (props.disabled || !editing.value) return
	const field = targets.get(index)
	if (!field?.isConnected) {
		problem.value = '请先点一下这一版的标题或正文。'
		return
	}
	const start = field.selectionStart ?? field.value.length
	const end = field.selectionEnd ?? start
	if (field.value.length + label.length - (end - start) > field.maxLength) {
		problem.value = '没有足够空间插入，请先缩短文字。'
		return
	}
	field.focus()
	field.setRangeText(label, start, end, 'end')
	field.dispatchEvent(new Event('input', { bubbles: true }))
}
function edit() {
	if (props.disabled || hold.value) return
	problem.value = ''
	editing.value = true
	emit('pending', true)
	if (props.modelValue) emit('update:modelValue', undefined)
}
function assign() {
	if (props.disabled || hold.value) return
	try {
		const plan = buildExperiment(
			props.copies,
			drafts.value.slice(0, count.value - 1),
			props.personFor,
			props.modelValue?.variants
		)
		problem.value = ''
		indexToShow.value = 0
		editing.value = false
		targets.clear()
		emit('update:modelValue', plan)
		emit('pending', false)
	} catch (error) {
		problem.value = error instanceof Error ? error.message : '请核对各版文案。'
	}
}
function leave() {
	editing.value = false
	indexToShow.value = 0
	problem.value = ''
	targets.clear()
	emit('update:modelValue', undefined)
	emit('pending', false)
}

// Never let a stale split follow a different list or override a manual edit.
watch(
	[() => props.copies.map(item => ({ ...item })), () => props.hasEdits],
	([copies, edits], [last, oldEdits]) => {
		const newList =
			copies.length !== last.length || copies.some((row, i) => row.recipient !== last[i].recipient)
		const changed =
			newList ||
			edits !== oldEdits ||
			copies.some((row, i) => row.subject !== last[i].subject || row.body !== last[i].body)
		if (changed && (editing.value || props.modelValue)) leave()
		if (newList) {
			count.value = 2
			drafts.value = versionNames.slice(1).map(() => ({ subject: '', body: '' }))
		}
	}
)
</script>

<style scoped>
.experiment,
fieldset {
	display: grid;
	min-width: 0;
	grid-template-columns: minmax(0, 1fr);
	gap: 10px;
	padding: 12px;
	border: 1px solid var(--border-color, #dce3e8);
	border-radius: 6px;
}
.experiment {
	margin: 12px 0;
	overflow-wrap: anywhere;
}
.experiment p,
fieldset {
	margin: 0;
}
.experiment small {
	display: block;
	font-size: 13px;
	opacity: 0.84;
}
.experiment input,
.experiment textarea,
.experiment select {
	display: block;
	padding: 8px;
	margin-top: 4px;
	width: 100%;
	min-width: 0;
	border: 1px solid var(--border-color, #b9c7ce);
	border-radius: 4px;
	background: transparent;
	color: inherit;
	font: inherit;
	box-sizing: border-box;
}
.experiment textarea {
	resize: vertical;
}
.experiment summary {
	cursor: pointer;
	font-weight: 600;
}
.experiment summary:focus-visible,
.experiment :is(input, textarea, select):focus-visible {
	outline: 2px solid #178555;
	outline-offset: 2px;
}
.experiment pre {
	max-height: 220px;
	overflow: auto;
	white-space: pre-wrap;
	font: inherit;
}
.risk ul {
	padding-left: 18px;
}
.risk li {
	margin-bottom: 6px;
}
</style>
