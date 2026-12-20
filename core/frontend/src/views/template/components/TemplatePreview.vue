<template>
	<modal :title="$t('market.template.preview.title')" width="min(820px, 96vw)" :footer="false">
		<VisualMail preview :value="content" />
	</modal>
</template>

<script lang="ts" setup>
import VisualMail from './VisualMail.vue'
import { useModal } from '@/hooks/modal/useModal'

const content = ref('')

const [Modal, modalApi] = useModal({
	onChangeState: isOpen => {
		if (isOpen) {
			const state = modalApi.getState<{ html: string }>()
			content.value = state.html || ''
		}
	},
})
</script>
