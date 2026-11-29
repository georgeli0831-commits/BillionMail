<template>
	<n-card :title="title" size="small">
		<strong class="text-20px">{{
			score.value === null ? '未知 / 待核实' : `${score.value} / 100`
		}}</strong>
		<p>{{ score.reason || '缺少可解释依据，等待核实。' }}</p>
		<p v-if="score.evidence_ids?.length">
			依据证据：{{ score.evidence_ids.map(id => `#${id}`).join('、') }}
		</p>
		<n-space v-if="score.unknowns?.length"
			><n-tag v-for="field in score.unknowns" :key="field" size="small" type="warning"
				>{{ findingLabel[field] || field }}待核实</n-tag
			></n-space
		>
	</n-card>
</template>
<script setup lang="ts">
import type { AISubScore } from '@/types/sourcing-ai'
import { findingLabel } from './state'
defineProps<{ title: string; score: AISubScore }>()
</script>
