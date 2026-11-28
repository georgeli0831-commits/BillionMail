<template>
	<container :label="label || 'Text Align'">
		<template #value>
			<n-radio-group v-model:value="value">
				<n-radio-button value="left">{{ editorLabel('Left') }}</n-radio-button>
				<n-radio-button value="center">{{ editorLabel('Center') }}</n-radio-button>
				<n-radio-button value="right">{{ editorLabel('Right') }}</n-radio-button>
			</n-radio-group>
		</template>
	</container>
</template>

<script lang="ts" setup>
import { editorLabel } from '../../i18n'
import Container from './BaseContainer.vue'

interface Props {
	label?: string
}

withDefaults(defineProps<Props>(), {
	label: '',
})

const value = defineModel<string>('value')
</script>
