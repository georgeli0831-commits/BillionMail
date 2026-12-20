<template>
	<section class="mail-studio">
		<div v-if="!preview" class="view-modes" role="group" aria-label="编辑方式">
			<button
				v-for="tab in tabs"
				:key="tab.id"
				type="button"
				:aria-pressed="mode === tab.id"
				@click="mode = tab.id">
				<i v-if="tab.id === 'source'" class="i-tdesign:code" aria-hidden="true"></i>{{ tab.name }}
			</button>
		</div>
		<div v-if="mode === 'visual'" class="mail-toolbar" role="group" aria-label="正文工具">
			<button
				v-for="item in fields"
				:key="item.label"
				type="button"
				:disabled="disabled"
				@mousedown.prevent
				@click="command('insertText', item.value)">
				{{ item.label }}
			</button>
			<button
				v-for="item in formats"
				:key="item.command"
				type="button"
				:disabled="disabled"
				@mousedown.prevent
				@click="command(item.command)">
				{{ item.label }}
			</button>
		</div>
		<textarea
			v-if="mode === 'source'"
			aria-label="HTML 源码"
			:disabled="disabled"
			spellcheck="false"
			:value="value"
			@input="edit(($event.target as HTMLTextAreaElement).value)" />
		<iframe
			v-else
			ref="frame"
			sandbox="allow-same-origin"
			referrerpolicy="no-referrer"
			:title="mode === 'visual' ? '可视编辑正文' : '邮件预览'"
			:srcdoc="frameShell"
			@load="mount" />
		<small v-if="mode === 'visual'"
			>直接点正文修改。联系人和公司仅在 Amanda 载入模板后按表格替换。</small
		>
		<small v-if="mode !== 'source'"
			><i class="i-icon-park-twotone:new-picture" aria-hidden="true"></i
			>编辑和预览时不加载外部图片，链接不可跳转。</small
		>
		<small v-if="omitted && mode === 'visual'" role="status"
			>部分内容不支持可视编辑，修改后仅保留支持的内容。需要保留原样请用 HTML 源码。</small
		>
	</section>
</template>

<script setup lang="ts">
import { frameShell, openMail } from '../visual-mail'

const props = defineProps<{ value: string; preview?: boolean; disabled?: boolean }>()
const emit = defineEmits<{ 'update:value': [value: string] }>()
const frame = ref<HTMLIFrameElement>()
const tabs = [
	{ id: 'visual', name: '可视编辑' },
	{ id: 'preview', name: '预览' },
	{ id: 'source', name: 'HTML 源码' },
]
const fields = [
	{ label: 'Dear 称呼', value: 'Dear {{contact}},\n\n' },
	{ label: '联系人', value: '{{contact}}' },
	{ label: '公司', value: '{{company}}' },
]
const formats = [
	{ label: '加粗', command: 'bold' },
	{ label: '斜体', command: 'italic' },
	{ label: '下划线', command: 'underline' },
	{ label: '撤销', command: 'undo' },
	{ label: '重做', command: 'redo' },
]
const mode = ref(props.preview ? 'preview' : 'visual')
const omitted = ref(false)
let savedRange: Range | undefined
let content: ReturnType<typeof openMail> | undefined
let current = ''
// Keyboard replacements (notably WebKit's dictation and text replacement)
// can change the DOM without a bubbling input event.
const edits = new MutationObserver(() => changed())
onBeforeUnmount(() => edits.disconnect())
watch(frame, () => edits.disconnect(), { flush: 'sync' })
// WebKit can share native undo history with the parent document. Keep undo
// local to this draft so redo never modifies the subject or another input.
const undo: string[] = []
const redo: string[] = []
function remember(stack: string[], value: string) {
	stack.push(value)
	let size = 0
	for (let i = stack.length - 1; i >= 0; i--) {
		size += stack[i].length
		if (size > 4_000_000 || stack.length - i > 40) {
			stack.splice(0, i + 1)
			break
		}
	}
}
const writable = computed(() => mode.value === 'visual' && !props.disabled)
function edit(value: string) {
	if (!props.disabled && !props.preview && current !== value) {
		remember(undo, current)
		redo.length = 0
		current = value
		emit('update:value', value)
	}
}
function repaint(doc: Document, source = props.value) {
	edits.disconnect()
	savedRange = undefined
	current = source
	content = openMail(current, doc)
	omitted.value = content.omitted
	doc.body.contentEditable = String(writable.value)
	if (!props.preview)
		edits.observe(doc.body, { subtree: true, childList: true, characterData: true })
}
function changed() {
	if (writable.value && content) edit(content.serialize())
}
function command(operation: string, value = '') {
	const doc = frame.value?.contentDocument
	if (!doc || !writable.value || !content) return
	if (operation === 'undo' || operation === 'redo') {
		const value = (operation === 'undo' ? undo : redo).pop()
		if (value === undefined) return
		remember(operation === 'undo' ? redo : undo, current)
		repaint(doc, value)
		emit('update:value', value)
		return
	}
	doc.body.focus()
	const selection = doc.getSelection()
	if (savedRange && doc.body.contains(savedRange.commonAncestorContainer)) {
		selection?.removeAllRanges()
		selection?.addRange(savedRange)
	}
	// Native formatting retains the selection and works with touch keyboards.
	doc.execCommand(operation, false, value)
	changed()
}
function mount() {
	const doc = frame.value?.contentDocument
	if (!doc) return
	repaint(doc)
	doc.addEventListener('selectionchange', () => {
		const selection = doc.getSelection()
		if (selection?.rangeCount && doc.body.contains(selection.anchorNode))
			savedRange = selection.getRangeAt(0).cloneRange()
	})
	doc.addEventListener('input', changed)
	doc.addEventListener('beforeinput', event => {
		if (event.inputType === 'historyUndo' || event.inputType === 'historyRedo') {
			event.preventDefault()
			command(event.inputType === 'historyUndo' ? 'undo' : 'redo')
		}
	})
	doc.addEventListener('drop', event => event.preventDefault())
	doc.addEventListener('paste', event => {
		event.preventDefault()
		if (writable.value)
			doc.execCommand('insertText', false, event.clipboardData?.getData('text/plain') || '')
	})
}
watch(
	() => props.value,
	value => {
		const doc = frame.value?.contentDocument
		if (value !== current) {
			undo.length = redo.length = 0
			current = value
			if (doc && content) repaint(doc)
		}
	}
)
watch(writable, flag => {
	const doc = frame.value?.contentDocument
	if (doc?.body) doc.body.contentEditable = String(flag)
})
</script>

<style scoped>
.mail-studio {
	width: 100%;
	min-width: 0;
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 8px;
}
.view-modes,
.mail-toolbar {
	display: flex;
	flex-wrap: wrap;
	gap: 6px;
}
i {
	display: inline-block;
	vertical-align: middle;
	margin-right: 4px;
}
button {
	font: inherit;
	cursor: pointer;
	color: var(--color-text-1);
	background: var(--color-bg-1);
	border: 1px solid var(--color-border-1, #dce1df);
	border-radius: 5px;
	min-height: 34px;
	padding: 0 10px;
}
button[aria-pressed='true'],
button:hover:not(:disabled) {
	background: var(--color-primary-2);
	color: var(--color-menu-active-2);
	border-color: var(--color-primary-1);
}
button:disabled {
	opacity: 0.55;
	cursor: default;
}
iframe,
textarea {
	display: block;
	width: 100%;
	min-width: 0;
	box-sizing: border-box;
	height: clamp(210px, 40dvh, 500px);
	background: white;
	border: 1px solid #d9dfdf;
	border-radius: 6px;
}
textarea {
	font: 14px/1.55 monospace;
	padding: 12px;
	color: #202622;
	resize: vertical;
}
small {
	font-size: 12px;
	color: var(--color-text-2);
	line-height: 1.5;
}
@media (max-width: 640px) {
	button {
		min-height: 38px;
		padding: 0 8px;
	}
}
</style>
