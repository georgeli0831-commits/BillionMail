<template>
	<container :label="editorLabel('Layout')">
		<template #value>
			<div class="w-140px">
				<n-select v-model:value="value" :options="options"></n-select>
			</div>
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

const value = defineModel<string>('value', {
	default: '',
})

const options = [
	{ get label() { return editorLabel('Horizontal') }, value: 'inline-block' },
	{ get label() { return editorLabel('Vertical') }, value: 'block' },
]

if (!value.value) {
	value.value = options[0].value
}
</script>
