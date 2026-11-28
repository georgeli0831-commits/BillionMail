<template>
	<div class="h-full pb-100px flex items-center justify-center">
		<n-empty size="large" :description="editorLabel('Please select a component')"></n-empty>
	</div>
</template>

<script lang="ts" setup>
import { editorLabel } from '../../i18n'
</script>
