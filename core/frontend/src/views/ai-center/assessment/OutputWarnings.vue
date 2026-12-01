<template>
	<n-alert v-if="warnings?.length" type="warning" class="my-12px">
		<span v-if="retained">部分条目未通过校验，未写入证据或联系人；已保留逐项合格的结论。</span>
		<span v-else>以下条目未通过校验并已丢弃，没有因这些条目新增证据或联系人。</span>
		没有把不合格事实降为推断，也不会自动重试。
		<ul v-if="visible.length">
			<li v-for="item in visible" :key="`${item.field}-${item.reason}`">
				{{ item.fieldLabel }}：{{ item.text }}
			</li>
		</ul>
		<span v-else>警告详情无法识别，请先核对版本。</span>
	</n-alert>
</template>
<script setup lang="ts">
import type { AIOutputWarning } from '@/types/ai-output-diagnostics'
import { safeAIOutputWarnings } from '@/types/ai-output-diagnostics'
const props = defineProps<{ warnings?: AIOutputWarning[]; retained: boolean }>()
const visible = computed(() => safeAIOutputWarnings(props.warnings))
</script>
