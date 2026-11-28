<template>
	<container :label="editorLabel('Alternate Text')">
		<template #options>
			<n-input v-model:value="value"></n-input>
		</template>
	</container>
</template>

<script lang="ts" setup>
import { editorLabel } from '../../i18n'
import Container from './BaseContainer.vue'

const value = defineModel<string>('value')
</script>

<style lang="scss" scoped></style>
