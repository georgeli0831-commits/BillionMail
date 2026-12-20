<template>
	<div class="rich-letter-preview" :style="{ '--accent': colors[design.theme] }">
		<div
			v-for="(b, i) in design.blocks"
			:key="i"
			class="design-part"
			:class="{ active: i === selected }">
			<slot name="before" :block="b" :index="i" />
			<div
				class="sheet-content"
				:class="{ editable: selected !== undefined }"
				@click="emit('select', i)">
				<strong v-if="b.kind === 'heading'">{{ b.text || '大标题' }}</strong>
				<hr v-else-if="b.kind === 'divider'" />
				<div v-else-if="b.kind === 'letter' || b.kind === 'text'" class="copy">
					{{ b.kind === 'letter' ? body || '请填写正文' : b.text || '请填写文字' }}
				</div>
				<template v-else>
					<component
						:is="interactive && publicLink(b.href) ? 'a' : 'div'"
						v-if="['image', 'gif', 'video'].includes(b.kind)"
						:href="interactive && publicLink(b.href) ? b.href : undefined"
						target="_blank"
						rel="noopener noreferrer">
						<img
							v-if="
								b.src &&
								picture(b.src, b.kind === 'gif') &&
								(media ||
									b.src.startsWith('data:') ||
									(brand && photos.some(p => p.src === b.src))) &&
								failed[i] !== b.src
							"
							:src="b.src"
							:alt="b.text"
							referrerpolicy="no-referrer"
							draggable="false"
							@error="failed[i] = b.src" />
						<span v-else class="sub"
							>{{
								b.src && failed[i] === b.src
									? '图片暂时打不开'
									: b.kind === 'video'
										? '视频封面'
										: b.kind === 'gif'
											? '动图'
											: '图片'
							}}
							· {{ b.text }}</span
						>
					</component>
					<component
						:is="interactive && !blockIssue(b) ? 'a' : 'span'"
						v-if="['button', 'whatsapp', 'video'].includes(b.kind)"
						:href="interactive && !blockIssue(b) ? b.href : undefined"
						class="cta"
						:class="b.kind"
						target="_blank"
						rel="noopener noreferrer"
						>{{ b.text || '按钮名称' }}</component
					>
				</template>
			</div>
			<slot name="after" :block="b" :index="i" />
		</div>
	</div>
</template>
<script setup lang="ts">
import { ref } from 'vue'
import { colors, publicLink, picture, blockIssue, type MailDesign } from './design'
import { photos } from './library'
defineProps<{
	design: MailDesign
	body: string
	media?: boolean
	brand?: boolean
	selected?: number
	interactive?: boolean
}>()
const emit = defineEmits<{ select: [index: number] }>()
const failed = ref<Record<number, string | undefined>>({})
</script>
<style scoped>
.rich-letter-preview {
	width: 100%;
	max-width: 600px;
	background: white;
	color: #202c28;
	text-align: left;
	margin: auto;
	overflow-wrap: anywhere;
}
.design-part {
	min-width: 0;
	position: relative;
}
.sheet-content {
	padding: 10px 20px;
	font:
		16px/1.55 Arial,
		sans-serif;
}
.sheet-content.editable {
	cursor: pointer;
}
.sheet-content .copy {
	white-space: pre-line;
}
.sheet-content strong {
	font:
		bold 24px/1.55 Arial,
		sans-serif;
	color: var(--accent);
}
.sheet-content img {
	width: 100%;
	display: block;
	max-width: 560px;
	height: auto;
}
.sheet-content hr {
	border: none;
	border-top: 1px solid #dce4df;
}
.cta {
	background: var(--accent);
	color: white;
	display: inline-block;
	padding: 12px 20px;
	border-radius: 6px;
	text-decoration: none;
	font-weight: bold;
	max-width: 100%;
	box-sizing: border-box;
}
.cta.whatsapp {
	background: #13764e;
}
.cta.video {
	margin-top: 20px;
}
.sub {
	background: #edf2f1;
	display: block;
	padding: 20px;
	color: #485b58;
	font-size: 14px;
}
</style>
