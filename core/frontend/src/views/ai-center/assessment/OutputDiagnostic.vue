<template>
	<p class="my-12px" role="status">
		模型输出校验未通过：{{ aiOutputErrorText(reason) }}
		证据门槛保持不变；没有保存模型原始回复，也不会自动再次调用。
	</p>
</template>
<script setup lang="ts">
import { aiOutputErrorText } from '@/types/ai-output-diagnostics'
import type { AIOutputErrorReason } from '@/types/ai-output-diagnostics'
defineProps<{ reason?: AIOutputErrorReason }>()
</script>
