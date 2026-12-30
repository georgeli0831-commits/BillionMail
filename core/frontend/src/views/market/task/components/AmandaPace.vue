<template>
	<section class="pace" aria-label="批量发送保护">
		<div v-if="status.interval_seconds" class="pace-line">
			<strong>发送间隔 · 至少 {{ status.interval_seconds }} 秒 / 封</strong>
			<n-button
				v-if="status.can_set_limit"
				size="small"
				:disabled="disabled"
				@click="open('interval')">
				设置发送间隔
			</n-button>
		</div>
		<p v-if="saving" role="status">正在核对发送设置…</p>
		<AmandaBounceNotice :count="status.bounce_24h" :direct="direct" />
		<div v-if="status.batch_paused" class="pause" role="status">
			<strong>批量发送已暂停</strong>
			<p>{{ status.pause_reason || '请先核对退信和邮件服务商的限制。' }}</p>
			<p>仍可写信和预览。请先查看「退信明细」，确认原因已处理。</p>
			<n-button v-if="status.can_set_limit" :disabled="disabled" @click="open('resume')"
				>解除暂停</n-button
			>
		</div>
		<n-modal
			:show="!!mode"
			preset="card"
			:title="resume ? '解除批量暂停' : '设置发送间隔'"
			:style="{ width: 'min(430px, calc(100vw - 24px))' }"
			@update:show="
				show => {
					if (!show) mode = ''
				}
			">
			<div class="pace-dialog">
				<template v-if="resume">
					<p>{{ status.pause_reason }}</p>
					<p>请先确认阿里限频已解除，反垃圾拦截已核实处理。如仍有限制，请保留暂停。</p>
					<p>
						解除后旧定时任务会停止，不会自动补发。请重新勾选、审核和确认定时，退订和禁联仍然生效。
					</p>
					<n-checkbox v-model:checked="confirmed" :disabled="disabled"
						>已检查退信及定时任务，确认解除本次暂停</n-checkbox
					>
				</template>
				<template v-else>
					<p>两封批量邮件之间至少等待多少秒？</p>
					<n-input
						v-model:value="text"
						:disabled="disabled"
						:input-props="{ inputmode: 'numeric', 'aria-label': '发送间隔秒数' }">
						<template #suffix>秒</template>
					</n-input>
					<p v-if="interval === null" role="alert">请输入 10 到 600 之间的整数。</p>
					<p v-else>
						可设 10–600 秒。按此间隔，50 封至少需要 {{ Math.ceil((49 * interval) / 60) }} 分钟。
					</p>
					<p>立即和定时发送共用，保存后影响后续提交。每日额度不变，保存不会发信或解除暂停。</p>
				</template>
				<n-flex justify="end">
					<n-button @click="mode = ''">取消</n-button>
					<n-button type="primary" :disabled="!ready" @click="submit">
						{{ resume ? '确认解除暂停' : '保存发送间隔' }}
					</n-button>
				</n-flex>
			</div>
		</n-modal>
	</section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { parseInterval, type AmandaStatus, type PaceChange } from '../amanda'
import AmandaBounceNotice from './AmandaBounceNotice.vue'

const props = defineProps<{
	status: AmandaStatus
	direct: boolean
	disabled: boolean
	saving: boolean
}>()
const emit = defineEmits<{ change: [change: PaceChange] }>()
const mode = ref<'interval' | 'resume' | ''>('')
const text = ref('')
const confirmed = ref(false)
const resume = computed(() => mode.value === 'resume')
const interval = computed(() => parseInterval(text.value))
const ready = computed(
	() =>
		!!mode.value &&
		!props.disabled &&
		props.status.can_set_limit &&
		(resume.value
			? confirmed.value && props.status.batch_paused && !!props.status.pause_version
			: interval.value !== null && interval.value !== props.status.interval_seconds)
)
watch(
	[() => props.status, () => props.disabled],
	() => {
		mode.value = ''
	},
	{ flush: 'sync' }
)
function open(value: 'interval' | 'resume') {
	if (props.disabled || !props.status.can_set_limit) return
	text.value = String(props.status.interval_seconds)
	confirmed.value = false
	mode.value = value
}
function submit() {
	if (!ready.value) return
	const change: PaceChange = resume.value
		? { resume: true, pause_version: props.status.pause_version! }
		: { interval_seconds: interval.value! }
	mode.value = ''
	emit('change', change)
}
</script>
<style scoped>
.pace {
	margin: 12px 0;
	line-height: 1.65;
}
.pace-line {
	display: flex;
	align-items: center;
	gap: 8px 12px;
	flex-wrap: wrap;
}
.pause {
	margin-top: 10px;
	padding: 12px 14px;
	border: 1px solid var(--color-border-1);
	border-inline-start: 4px solid #bd7f23;
	border-radius: 6px;
	background: var(--color-bg-2);
}
.pause p {
	margin: 6px 0;
}
.pace-dialog {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 12px;
	line-height: 1.7;
	overflow-wrap: anywhere;
}
.pace-dialog :deep(input) {
	font-size: 16px;
}
@media (max-width: 640px) {
	.pace :deep(.n-button),
	.pace-dialog :deep(.n-button) {
		min-height: 40px;
	}
}
</style>
