<template>
	<div
		v-if="Number.isSafeInteger(count) && (count ?? 0) > 0"
		class="bounce-notice"
		role="status">
		<strong>近 24 小时有 {{ count }} 封普通退信，仅作提醒。</strong>硬退信地址仍禁发。
		<div v-if="!direct">单个地址被拒收或无效时，记录回执后按原间隔继续下一封。</div>
	</div>
</template>

<script setup lang="ts">
defineProps<{ count?: number; direct: boolean }>()
</script>

<style scoped>
.bounce-notice {
	margin-top: 10px;
	line-height: 1.65;
	overflow-wrap: anywhere;
	padding: 10px 12px;
	border-inline-start: 4px solid #bd7f23;
	background: var(--color-bg-2);
}
</style>
