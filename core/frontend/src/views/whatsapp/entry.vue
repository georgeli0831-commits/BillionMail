<template>
	<workspace v-if="capability.enabled" />
	<div v-else class="p-24px">
		<n-alert type="info" role="status">{{
			capability.state === 'loading'
				? '正在核对 WhatsApp 功能状态…'
				: 'WhatsApp 人工工作区尚未启用或暂时不可用。'
		}}</n-alert>
	</div>
</template>
<script setup lang="ts">
import useWhatsAppStore from '@/store/modules/whatsapp'
import Workspace from './index.vue'
const capability = useWhatsAppStore()
</script>
