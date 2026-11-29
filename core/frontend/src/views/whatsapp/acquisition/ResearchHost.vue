<template>
	<n-card title="AI 补充 WhatsApp 资料" class="mb-16px">
		<n-empty v-if="!entry" description="从筛选结果中选择一家公司，再核对本次 AI 补充参数" />
		<template v-else>
			<n-flex justify="space-between" align="center"
				><strong
					>{{ companyName || `公司 #${entry.company_id}` }} · 快照 v{{
						entry.company_version
					}}</strong
				><n-button :disabled="busy" @click="emit('close')">关闭本次选择</n-button></n-flex
			>
			<n-alert type="info" class="my-16px"
				>选择公司只打开资料补充表单，不会自动启动研究。使用同一套 AI 研判与来源保护，补充目标为
				WhatsApp
				资料，网页研究仅访问公开页面；已有文件内容仍是导入声明，公开性未核实。不会自动创建账号、同意记录或发送消息。</n-alert
			>
			<slot name="assessment" :entry="entry">
				<n-alert type="warning">AI 补充表单尚在接入，当前仅保留本次选择，不会启动任务。</n-alert>
			</slot>
		</template>
	</n-card>
</template>
<script setup lang="ts">
import type { AcquisitionSelection, AssessmentSlot } from '@/types/whatsapp-acquisition'
defineProps<{ entry: AcquisitionSelection | null; companyName: string; busy: boolean }>()
const emit = defineEmits<{ close: [] }>()
defineSlots<{ assessment: AssessmentSlot }>()
</script>
