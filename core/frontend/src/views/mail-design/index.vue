<template>
	<TemplateLayout />
	<main ref="studio" class="mail-design-studio">
		<header class="studio-top row">
			<div>
				<h1>邮件设置</h1>
				<p>先做图文模板，再到 Amanda 里选客户、写信和审核。</p>
			</div>
			<div class="actions">
				<select
					aria-label="打开已保存模板"
					:disabled="busy || !saved.length"
					:value="id || 0"
					@change="openSaved">
					<option :value="0">{{ saved.length ? '我的图文模板' : '还没有保存的模板' }}</option>
					<option v-for="t in saved" :key="t.id" :value="t.id">{{ t.temp_name }}</option>
				</select>
				<button @click="show = !show">{{ show ? '继续编辑' : '客户预览' }}</button>
				<button v-if="id" :disabled="busy" @click="save(true)">另存为</button>
				<button class="primary" :disabled="busy" @click="save(false)">
					{{ busy ? '处理中…' : '保存图文模板' }}
				</button>
			</div>
		</header>
		<div v-if="notice || id || failed" class="status row" role="status">
			<span>{{
				notice ||
				(failed
					? '暂时没能打开已保存的模板，可以先用下面的样式。'
					: dirty
						? '有修改尚未保存。'
						: '模板已保存。')
			}}</span>
			<button v-if="failed" @click="load">重新打开</button>
			<button v-if="id && !dirty" class="primary" @click="use">用这份模板写邮件 →</button>
		</div>
		<template v-if="!show">
			<section class="patterns" aria-label="选择起始样式">
				<button
					v-for="(p, i) in presets"
					:key="p.name"
					:disabled="busy"
					:aria-pressed="!id && base === i"
					@click="preset(i)">
					<img :src="photos[p.cover].src" referrerpolicy="no-referrer" alt="" /><span>{{
						p.name
					}}</span>
				</button>
				<button :disabled="busy" :aria-pressed="!id && base === -1" @click="preset(-1)">
					＋ 空白模板
				</button>
			</section>
			<section class="settings panel">
				<label>模板名称<input v-model="name" maxlength="64" placeholder="给模板取个名字" /></label>
				<div>
					<div class="row">
						<label for="letter-title">邮件标题</label
						><span class="actions"
							><button class="minor" @click="insert('contact')">＋ 联系人</button
							><button class="minor" @click="insert('company')">＋ 公司</button></span
						>
					</div>
					<input
						id="letter-title"
						ref="title"
						maxlength="160"
						:value="showFields(form.subject)"
						placeholder="客户收到的标题"
						@input="form.subject = readFields(($event.target as HTMLInputElement).value)" />
				</div>
				<div>
					<div class="legend">主题色</div>
					<div class="actions">
						<button
							v-for="(color, key) in colors"
							:key="key"
							class="swatch"
							:aria-pressed="key === design.theme"
							:aria-label="themes[key]"
							:title="themes[key]"
							:style="{ backgroundColor: color }"
							@click="design.theme = key">
							{{ key === design.theme ? '✓' : '' }}
						</button>
					</div>
				</div>
			</section>
			<section class="studio-area">
				<aside class="panel controls">
					<div class="row">
						<h2>添加模块</h2>
						<small>{{ blocks.length }} / 16</small>
					</div>
					<div class="pieces">
						<button
							v-for="item in tray"
							:key="item"
							:draggable="true"
							:disabled="blocks.length >= 16 || busy"
							@dragstart="dragIn($event, item)"
							@click="add(item, selected + 1)">
							<span aria-hidden="true">＋</span>{{ kinds[item] }}
						</button>
					</div>
					<p>点一下加到选中内容下方，也能拖到画面中。</p>
					<template v-if="!compact">
						<div class="row edit-head">
							<h2>编辑{{ kinds[current.kind] }}</h2>
							<small>{{ Math.ceil(total / 1024) }} / 240 KB</small>
						</div>
						<BlockEditor
							:key="editorKey"
							:b="current"
							:body="form.body"
							:recent="recent"
							@update="change"
							@write="form.body = $event"
							@file="choose" />
					</template>
				</aside>
				<section
					ref="canvas"
					class="canvas panel"
					aria-label="邮件排版"
					@dragover.prevent
					@drop.prevent="drop($event, blocks.length)">
					<div class="row canvas-title">
						<h2>邮件排版</h2>
						<button v-if="hasExternal" @click="media = !media">
							{{ media ? '收起外部图片' : '加载外部图片' }}</button
						><small>按住 ⠿ 拖动 · 点内容修改</small>
					</div>
					<DesignPreview
						:design="design"
						:selected="selected"
						:media="media"
						brand
						:body="showFields(form.body)"
						@select="select">
						<template #before="{ block, index }">
							<div
								class="part-tools"
								:data-pos="index"
								:class="{ moving: from === index, aim: to === index }">
								<button
									class="grip"
									:aria-label="'拖动第' + (index + 1) + '个模块'"
									@pointerdown="begin($event, index)"
									@pointermove="move"
									@pointerup="finish"
									@pointercancel="cancel"
									@lostpointercapture="cancel"
									@click.prevent>
									⠿
								</button>
								<button
									class="block-name"
									:aria-label="'编辑第' + (index + 1) + '个' + kinds[block.kind]"
									@click="select(index)">
									{{ kinds[block.kind] }} <span v-if="index === selected">· 编辑中</span>
								</button>
								<button title="上移" :disabled="index === 0" @click="reorder(index, index - 1)">
									↑
								</button>
								<button
									title="下移"
									:disabled="index === blocks.length - 1"
									@click="reorder(index, index + 1)">
									↓
								</button>
								<button
									v-if="block.kind !== 'letter'"
									title="复制"
									:disabled="blocks.length >= 16"
									@click="duplicate(index)">
									复制
								</button>
								<button v-if="block.kind !== 'letter'" title="移除" @click="remove(index)">
									移除
								</button>
							</div>
						</template>
						<template #after="{ index }">
							<div v-if="compact && selected === index" class="mobile-edit">
								<BlockEditor
									:key="editorKey"
									:b="current"
									:body="form.body"
									:recent="recent"
									@update="change"
									@write="form.body = $event"
									@file="choose" />
							</div>
						</template>
					</DesignPreview>
					<div class="row canvas-title">
						<button @click="studio?.scrollIntoView({ block: 'start' })">回到顶部</button>
						<button @click="show = true">客户预览</button
						><button class="primary" :disabled="busy" @click="save(false)">保存模板</button>
					</div>
				</section>
			</section>
		</template>
		<div v-else class="proof panel">
			<div class="row">
				<h2>客户预览</h2>
				<div class="actions">
					<button :aria-pressed="narrow" @click="narrow = !narrow">
						{{ narrow ? '电脑宽度' : '手机宽度' }}</button
					><button v-if="hasExternal" @click="media = !media">
						{{ media ? '收起外部图片' : '加载外部图片' }}
					</button>
				</div>
			</div>
			<p>用虚构客户 Alice 和公司 Bridge 演示。实际发信前会再加上签名和退订信息。</p>
			<p v-if="problem" class="note">{{ problem }}</p>
			<div class="sample" :class="{ narrow }">
				<h2>{{ personalizeSubject(form.subject, example, form.body) }}</h2>
				<DesignPreview
					:design="design"
					:body="personalizeText(form.body, example)"
					brand
					:media="media"
					interactive />
			</div>
			<button @click="show = false">返回排版</button>
		</div>
	</main>
</template>
<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount, nextTick, onMounted } from 'vue'
import { useRoute, useRouter, onBeforeRouteLeave } from 'vue-router'
import { useMediaQuery } from '@vueuse/core'
import { addTemplate, getTemplateAll, updateTemplate } from '@/api/modules/market/template'
import { useUserStore } from '@/store'
import type { Template } from '../template/interface'
import {
	labels,
	readFields,
	showFields,
	incompleteFields,
	type Field,
} from '../market/task/merge-copy'
import { personalizeSubject, personalizeText } from '../market/task/amanda'
import {
	colors,
	blockIssue,
	inlineSize,
	isDesignTemplate,
	chatLink,
	kinds,
	validDesign,
	serialize,
	readTemplate,
	imageBudget,
	type Block,
	type Kind,
	type Layout,
} from './design'
import { newBlock, presets, photos, localPicture } from './library'
import TemplateLayout from '../template/components/TemplateLayout.vue'
import DesignPreview from './DesignPreview.vue'
import BlockEditor from './BlockEditor.vue'

const studio = ref<HTMLElement>(),
	title = ref<HTMLInputElement>(),
	canvas = ref<HTMLElement>()
const user = useUserStore(),
	route = useRoute(),
	router = useRouter()
const compact = useMediaQuery('(max-width: 1020px)')
const themes = { forest: '松绿', navy: '海蓝', clay: '陶土' }
const tray: Kind[] = ['image', 'video', 'gif', 'whatsapp', 'heading', 'text', 'button', 'divider']
const example = { contact: 'Alice', company: 'Bridge' }
const saved = ref<Template[]>([]),
	id = ref(0),
	base = ref(0),
	selected = ref(0),
	epoch = ref(0)
const form = ref<Layout>(copy(presets[0])),
	name = ref(presets[0].name)
const busy = ref(false),
	failed = ref(false),
	notice = ref(''),
	media = ref(false),
	show = ref(false),
	narrow = ref(false)
const design = computed(() => form.value.design),
	blocks = computed(() => design.value.blocks)
const current = computed(() => blocks.value[selected.value])
const editorKey = computed(() => epoch.value + '-' + selected.value + '-' + current.value.kind)
const total = computed(() => blocks.value.reduce((n, b) => n + inlineSize(b.src), 0))
const hasExternal = computed(() =>
	blocks.value.some(b => b.src?.startsWith('https://') && !photos.some(p => p.src === b.src))
)
const snapshot = computed(() => JSON.stringify([name.value, form.value]))
const baseline = ref(snapshot.value)
const dirty = computed(() => baseline.value !== snapshot.value)
const recent = computed(() => {
	const numbers = new Set<string>()
	for (const row of saved.value) {
		try {
			for (const block of readTemplate(row)?.design.blocks || [])
				if (block.kind === 'whatsapp' && chatLink(block.href))
					numbers.add(new URL(block.href).pathname.slice(1))
		} catch {
			continue
		}
		if (numbers.size >= 3) break
	}
	return Array.from(numbers).slice(0, 3)
})
const problem = computed(() => {
	if (!name.value.trim()) return '请给模板取个名字。'
	const v = form.value
	if (!v.subject.trim() || Array.from(v.subject).length > 160 || /[\r\n]/.test(v.subject))
		return '请填写一行邮件标题，最多 160 个字。'
	if (!v.body.trim() || new TextEncoder().encode(v.body).length > 32000)
		return '请检查邮件正文是否为空或过长。'
	if (incompleteFields(personalizeText(v.subject + '\n' + v.body, example)))
		return '请用「联系人」和「公司」按钮重新插入称呼。'
	const i = blocks.value.findIndex(b => !!blockIssue(b))
	if (i >= 0) return '第 ' + (i + 1) + ' 个模块 · ' + blockIssue(blocks.value[i])
	if (!validDesign(design.value)) return '请减少随信图片，合计最多 240 KB。'
	return ''
})
function copy(v: Layout): Layout {
	return JSON.parse(JSON.stringify({ design: v.design, subject: v.subject, body: v.body }))
}
function tell(s: string) {
	notice.value = s
	studio.value?.scrollIntoView({ block: 'start' })
}
function canLeave() {
	return !user.isLogin || !dirty.value || window.confirm('还有修改没保存。要放弃这些修改吗？')
}
onBeforeRouteLeave(() => !user.isLogin || (!busy.value && canLeave()))
function guard(e: BeforeUnloadEvent) {
	if (dirty.value) {
		e.preventDefault()
		e.returnValue = ''
	}
}
onMounted(() => {
	window.addEventListener('beforeunload', guard)
	void load()
})
let revision = 0
onBeforeUnmount(() => {
	revision++
	window.removeEventListener('beforeunload', guard)
})
watch(
	() => user.login.token,
	() => {
		revision++
		saved.value = []
		busy.value = false
		reset(presets[0], presets[0].name, 0, 0)
		if (user.isLogin) void load()
	}
)
watch(
	snapshot,
	() => {
		notice.value = ''
		media.value = false
	},
	{ flush: 'sync' }
)
watch(show, () => studio.value?.scrollIntoView({ block: 'start' }))
function reset(value: Layout, label: string, saveId: number, style: number) {
	epoch.value++
	selected.value = 0
	show.value = false
	media.value = false
	notice.value = ''
	name.value = label
	id.value = saveId
	base.value = style
	form.value = copy(value)
	baseline.value = snapshot.value
}
function preset(i: number) {
	if (!canLeave()) return
	if (i < 0)
		reset(
			{
				subject: '',
				body: 'Dear {{contact}},\n\n',
				design: { theme: 'forest', blocks: [{ kind: 'letter' }] },
			},
			'',
			0,
			-1
		)
	else reset(presets[i], presets[i].name, 0, i)
}
function open(row: Template) {
	try {
		const value = readTemplate(row)
		if (value && canLeave()) reset(value, row.temp_name, row.id, -2)
	} catch {
		tell('这份图文模板没有完整打开。请换一份模板。')
	}
}
function openSaved(e: Event) {
	const el = e.target as HTMLSelectElement
	const row = saved.value.find(t => t.id === Number(el.value))
	if (row) open(row)
	el.value = String(id.value)
}
async function load() {
	const seq = ++revision
	if (!user.isLogin) return
	failed.value = false
	try {
		const result = await getTemplateAll()
		if (seq !== revision) return
		if (result != null && !Array.isArray(result)) throw new Error()
		saved.value = Array.isArray(result) ? result.filter(isDesignTemplate) : []
		const row = saved.value.find(t => t.id === Number(route.query.edit))
		if (row && !dirty.value && !id.value && !busy.value) open(row)
	} catch {
		if (seq === revision) failed.value = true
	}
}
async function save(asNew: boolean) {
	if (busy.value) return
	if (problem.value) {
		const i = blocks.value.findIndex(b => !!blockIssue(b))
		if (i >= 0) {
			show.value = false
			selected.value = i
		}
		tell(problem.value)
		return
	}
	let label = name.value.trim()
	if (asNew) {
		const proposed = window.prompt('新模板名称', label + ' 副本')
		if (!proposed?.trim()) return
		label = proposed.trim()
	}
	const existing = asNew ? 0 : id.value
	if (label.length > 64 || saved.value.some(row => row.id !== existing && row.temp_name === label))
		return tell('换个模板名称，避免和已有模板重复。')
	const data = { ...serialize(form.value), temp_name: label }
	const seq = ++revision,
		before = snapshot.value
	busy.value = true
	try {
		let key = existing
		if (key) await updateTemplate({ ...data, id: key })
		else {
			const response: unknown = await addTemplate(data)
			key = Number((response as { id?: number })?.id)
		}
		if (seq !== revision) return
		if (!Number.isSafeInteger(key) || key <= 0) throw new Error()
		const row = { ...data, id: key } as Template
		saved.value = [row, ...saved.value.filter(t => t.id !== key)]
		if (before === snapshot.value) {
			id.value = key
			name.value = label
			baseline.value = snapshot.value
			tell('已保存「' + label + '」，还没有发信。')
		} else {
			if (!asNew) id.value = key
			tell('已保存上一版。刚才修改的内容请再保存一次。')
		}
	} catch {
		if (seq === revision) tell('未能确认保存，请检查模板名称和网络后再试。')
	} finally {
		if (seq === revision) busy.value = false
	}
}
function use() {
	if (id.value && !dirty.value)
		void router.push({ path: '/market', query: { mode: 'amanda', design: String(id.value) } })
}
function insert(field: Field) {
	const el = title.value
	if (!el) return
	el.setRangeText(labels[field], el.selectionStart, el.selectionEnd, 'end')
	form.value.subject = readFields(el.value)
	el.focus()
}
function change(p: Partial<Block>) {
	Object.assign(current.value, p)
}
function scrollTo(i: number) {
	void nextTick(() =>
		canvas.value?.querySelector('[data-pos="' + i + '"]')?.scrollIntoView({ block: 'center' })
	)
}
function select(i: number) {
	selected.value = i
	if (compact.value) scrollTo(i)
}
function add(kind: Kind, i: number) {
	if (busy.value || blocks.value.length >= 16 || !tray.includes(kind)) return
	blocks.value.splice(i, 0, newBlock(kind))
	selected.value = i
	epoch.value++
	scrollTo(i)
}
function remove(i: number) {
	if (blocks.value[i].kind === 'letter') return
	blocks.value.splice(i, 1)
	selected.value = Math.min(blocks.value.length - 1, i)
	epoch.value++
}
function duplicate(i: number) {
	const b = blocks.value[i]
	if (b.kind === 'letter' || blocks.value.length >= 16) return
	if (inlineSize(b.src) + total.value > imageBudget)
		return tell('重复图片会超出随信容量，请改用图片网址。')
	blocks.value.splice(i + 1, 0, { ...b })
	selected.value = i + 1
	epoch.value++
	scrollTo(i + 1)
}
async function choose(file: File, block = current.value) {
	if (busy.value) return
	busy.value = true
	const seq = revision
	try {
		const src = await localPicture(
			file,
			imageBudget - total.value + inlineSize(block.src),
			block.kind === 'gif'
		)
		if (seq === revision && blocks.value.includes(block)) block.src = src
	} catch (e) {
		if (seq === revision) tell((e as Error).message)
	} finally {
		if (seq === revision) busy.value = false
	}
}
function reorder(i: number, j: number) {
	if (j < 0 || j >= blocks.value.length || i === j) return
	const ordered = blocks.value.slice()
	ordered.splice(j, 0, ordered.splice(i, 1)[0])
	selected.value = j
	design.value.blocks = ordered
	epoch.value++
	scrollTo(j)
}
const from = ref(-1),
	to = ref(-1)
function begin(e: PointerEvent, i: number) {
	if (e.button !== 0 || !e.isPrimary) return
	;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
	from.value = to.value = i
}
function move(e: PointerEvent) {
	if (from.value < 0) return
	const target = document.elementFromPoint(e.clientX, e.clientY)?.closest('.design-part')
	if (!target || !canvas.value?.contains(target)) return
	to.value = Number(target.querySelector<HTMLElement>('[data-pos]')?.dataset.pos ?? from.value)
}
function cancel() {
	from.value = to.value = -1
}
function finish() {
	if (from.value !== -1) reorder(from.value, to.value)
	cancel()
}
function dragIn(e: DragEvent, item: Kind) {
	e.dataTransfer?.setData('application/x-okwhip-block', item)
}
function drop(e: DragEvent, end: number) {
	const root = (e.target as HTMLElement)?.closest('.design-part')
	const i = Number(root?.querySelector<HTMLElement>('[data-pos]')?.dataset.pos ?? end)
	const file = e.dataTransfer?.files[0]
	if (file) {
		if (busy.value) return
		const b = blocks.value[i]
		if (b && ['image', 'gif', 'video'].includes(b.kind)) {
			selected.value = i
			void choose(file, b)
			return
		}
		if (blocks.value.length >= 16) return tell('请先移除一个模块。')
		const kind = file.type === 'image/gif' ? 'gif' : 'image'
		add(kind, i)
		void choose(file)
		return
	}
	const k = e.dataTransfer?.getData('application/x-okwhip-block') as Kind
	if (tray.includes(k)) add(k, i)
}
</script>
<style lang="scss" src="./editor.scss"></style>
