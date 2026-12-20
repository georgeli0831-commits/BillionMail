<template>
	<div class="block-editor">
		<template v-if="b.kind === 'letter'">
			<div class="actions">
				<button @click="emit('write', greeting(body))">一键称呼</button>
				<button @click="insert('contact')">联系人</button
				><button @click="insert('company')">公司</button>
			</div>
			<label
				>邮件正文<textarea
					ref="letter"
					rows="9"
					:value="showFields(body)"
					@input="emit('write', readFields(input($event)))"></textarea>
			</label>
			<p>标题和正文中的姓名、公司将在 Amanda 里按表格替换。</p>
		</template>
		<p v-else-if="b.kind === 'divider'">用横线分开两段内容。拖动左侧手柄或点上下箭头调整顺序。</p>
		<template v-else>
			<label v-if="b.kind === 'text'"
				>补充文字<textarea
					rows="5"
					maxlength="1000"
					:value="b.text"
					@input="change({ text: input($event) })"></textarea>
			</label>
			<label v-else
				>{{
					b.kind === 'heading'
						? '大标题'
						: b.kind === 'video'
							? '播放按钮文字'
							: hasMedia
								? '图片说明'
								: '按钮文字'
				}}
				<input maxlength="120" :value="b.text" @input="change({ text: input($event) })"
			/></label>
			<template v-if="b.kind === 'whatsapp'">
				<label
					>WhatsApp 号码（含国家区号）<input
						v-model="number"
						type="tel"
						placeholder="+ 国家区号和号码"
						autocomplete="off"
						maxlength="28"
						@input="setChat(input($event), message)"
				/></label>
				<div v-if="recent.length" class="actions">
					<button v-for="n in recent" :key="n" @click="use(n)">使用 +{{ n }}</button>
				</div>
				<label
					>客户点开后的预填消息<textarea
						v-model="message"
						rows="3"
						maxlength="220"
						@input="setChat(number, input($event))"></textarea>
				</label>
				<p>打开 WhatsApp 对话，消息由客户自己发送。号码随模板保存。</p>
				<a v-if="chatLink(b.href)" :href="b.href" target="_blank" rel="noreferrer noopener"
					>打开 WhatsApp 检查号码 ↗</a
				>
			</template>
			<label v-else-if="b.kind === 'button' || b.kind === 'video'"
				>{{ b.kind === 'video' ? '视频播放网址' : '按钮跳转网址' }}
				<input
					type="url"
					placeholder="https://"
					maxlength="1024"
					:value="b.href"
					@input="change({ href: input($event).trim() })"
			/></label>
			<template v-if="hasMedia">
				<p v-if="b.kind === 'video'">
					选择一张视频封面，客户点封面或按钮后打开视频。请使用已发布的视频链接。
				</p>
				<label
					class="pick"
					@dragover.prevent
					@drop.prevent.stop="file($event.dataTransfer?.files[0])">
					{{
						b.kind === 'gif'
							? '选择 GIF 动图'
							: b.kind === 'video'
								? '选择视频封面'
								: '从设备选择图片'
					}}<span>或拖放到这里</span>
					<input
						type="file"
						:aria-label="b.kind === 'gif' ? '本地动图' : '本地图片'"
						:accept="b.kind === 'gif' ? 'image/gif' : 'image/png,image/jpeg,image/webp,image/gif'"
						@change="choose" />
				</label>
				<p v-if="b.src?.startsWith('data:')">已选随信图片。填入网址或再选一张即可替换。</p>
				<div v-if="b.kind !== 'gif'" class="photos">
					<button
						v-for="(p, i) in photos"
						:key="p.src"
						:aria-pressed="b.src === p.src"
						:aria-label="'选择' + p.label"
						@click="change({ src: p.src, ...(b.kind === 'image' ? { text: p.text } : {}) })">
						<img :src="p.src" alt="" referrerpolicy="no-referrer" />{{ p.label }}
					</button>
				</div>
				<label
					>{{ b.kind === 'video' ? '封面' : b.kind === 'gif' ? '动图' : '图片' }}网址
					<input
						type="url"
						placeholder="https://"
						:value="b.src?.startsWith('data:') ? '' : b.src"
						maxlength="1024"
						@input="change({ src: input($event).trim() })"
				/></label>
				<p>本地图片自动压缩，GIF 保留动画。随信图片合计最多 240 KB，较大文件请用网址。</p>
			</template>
		</template>
		<p v-if="blockIssue(b)" class="note">{{ blockIssue(b) }}</p>
	</div>
</template>
<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { readFields, showFields, greeting, labels, type Field } from '../market/task/merge-copy'
import { whatsApp, chatLink, blockIssue, type Block } from './design'
import { photos } from './library'
const props = defineProps<{ b: Block; body: string; recent: string[] }>()
const emit = defineEmits<{
	update: [patch: Partial<Block>]
	write: [body: string]
	file: [file: File]
}>()
const hasMedia = ['video', 'image', 'gif'].includes(props.b.kind)
const letter = ref<HTMLTextAreaElement>()
const chat = chatLink(props.b.href) ? new URL(props.b.href) : undefined
const number = ref(chat ? '+' + chat.pathname.slice(1) : '')
const message = ref(
	chat?.searchParams.get('text') ?? (chat ? '' : 'Hello Amanda, I would like more information.')
)
function input(e: Event) {
	return (e.target as HTMLInputElement).value
}
function change(patch: Partial<Block>) {
	emit('update', patch)
}
function file(f?: File) {
	if (f) emit('file', f)
}
function choose(e: Event) {
	const el = e.target as HTMLInputElement
	file(el.files?.[0])
	el.value = ''
}
function use(n: string) {
	number.value = '+' + n
	setChat(number.value, message.value)
}
function setChat(num: string, msg: string) {
	change({ href: whatsApp(num, msg) })
}
function insert(field: Field) {
	const el = letter.value
	if (!el) return
	el.setRangeText(labels[field], el.selectionStart, el.selectionEnd, 'end')
	emit('write', readFields(el.value))
	void nextTick(() => el.focus())
}
</script>
