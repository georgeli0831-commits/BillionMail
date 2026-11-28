<template>
	<Container :label="editorLabel('Content')">
		<template #options>
			<div>
				<n-input v-model:value="value"></n-input>
			</div>
		</template>
	</Container>
</template>

<script lang="ts" setup>
import { editorLabel } from '../../i18n'
import Container from './BaseContainer.vue'

const value = defineModel<string>('value')
</script>
