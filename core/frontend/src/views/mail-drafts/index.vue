<template>
	<main class="mail-drafts">
		<TemplateLayout />
		<div class="page">
			<header>
				<h1>草稿箱</h1>
				<n-button @click="router.push('/market?mode=amanda')">返回邮件营销</n-button>
			</header>
			<AmandaEntry v-slot="{ initialStatus }" can-restore drafts>
				<DraftList v-if="initialStatus.can_set_limit" />
				<p v-else role="alert">当前账号无法查看 Amanda 的草稿，请切换到邮箱负责人账号。</p>
			</AmandaEntry>
		</div>
	</main>
</template>
<script setup lang="ts">
import { useRouter } from 'vue-router'
import AmandaEntry from '../market/task/components/AmandaEntry.vue'
import TemplateLayout from '../template/components/TemplateLayout.vue'
import DraftList from './DraftList.vue'
const router = useRouter()
</script>
<style scoped>
.mail-drafts {
	height: 100%;
	overflow: auto;
	padding: clamp(12px, 2vw, 28px);
	box-sizing: border-box;
}
.page {
	max-width: 1040px;
	margin: 0 auto;
}
header {
	display: flex;
	align-items: center;
	justify-content: space-between;
	flex-wrap: wrap;
	gap: 8px;
	margin: 0 0 18px;
}
h1 {
	font-size: 22px;
	font-weight: 600;
	margin: 0;
}
</style>
