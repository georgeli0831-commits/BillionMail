<template>
	<n-alert v-if="capability.enabled" :type="failed ? 'error' : 'info'" class="mb-20px">
		<template v-if="failed">{{ t('outreach.suppressions.countFailed') }}</template>
		<template v-else>
			{{ t('outreach.suppressions.rangeCount') }}：<strong>{{ loading ? '…' : count }}</strong>
			<span class="ml-12px">{{ t('outreach.suppressions.countHelp') }}</span>
		</template>
	</n-alert>
</template>

<script lang="ts" setup>
import { getTaskSendCount } from '@/api/modules/market/task'
import useSuppressionStore from '@/store/modules/suppression'
import { suppressionCount } from '@/views/outreach/suppressions/state'

const { t } = useI18n()
const props = defineProps<{ taskId: number; time: [number, number] }>()
const capability = useSuppressionStore()
const loading = ref(false)
const failed = ref(false)
const count = ref<number | undefined>()
let sequence = 0

watch(
	() => [capability.enabled, props.taskId, ...props.time],
	async () => {
		if (!capability.enabled) return
		const request = ++sequence
		loading.value = true
		failed.value = false
		count.value = undefined
		try {
			const data: unknown = await getTaskSendCount({
				task_id: props.taskId,
				start_time: Math.floor(props.time[0] / 1000),
				end_time: Math.floor(props.time[1] / 1000),
			})
			if (request !== sequence) return
			const value =
				typeof data === 'object' && data !== null && 'suppressed_count' in data
					? suppressionCount(data.suppressed_count)
					: undefined
			if (value === undefined) throw new Error('Missing suppression count')
			count.value = value
		} catch {
			if (request === sequence) failed.value = true
		} finally {
			if (request === sequence) loading.value = false
		}
	},
	{ immediate: true }
)
</script>
