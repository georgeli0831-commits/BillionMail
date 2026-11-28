<template>
	<n-alert v-if="showWarning" type="warning" class="mb-16px" :show-icon="true">
		{{ t('market.task.edit.unsubscribeWarning') }}
	</n-alert>
</template>

<script setup lang="ts">
import useUnsubscribeStore from '@/store/modules/unsubscribe'
import { showUnsubscribeWarning } from '../unsubscribe-warning'

const props = defineProps<{ templateId?: number | null; content: string }>()
const { t } = useI18n()
const capability = useUnsubscribeStore()
const showWarning = computed(() => showUnsubscribeWarning(capability.enabled, props.templateId, props.content))
</script>
