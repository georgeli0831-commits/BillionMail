<template>
	<div>
		<div class="flex items-center mb-12px">
			<span class="font-bold text-basic text-14px">{{ $t('settings.common.api.title') }}</span>
			<n-button class="ml-8px" text type="primary" @click="handleClickHelp">
				{{ $t('common.actions.help') }}
			</n-button>
		</div>

		<div class="flex items-center mb-16px">
			<n-switch :value="apiInfo.api_doc_enabled" @update:value="onUpdateEnabled"> </n-switch>
			<span class="ml-8px text-desc">{{ $t('settings.common.api.enableApi') }}</span>
		</div>

		<div class="grid grid-cols-1 md:grid-cols-2 gap-16px mb-16px">
			<div>
				<n-input :value="apiInfo.api_doc_url" readonly></n-input>
				<p class="mt-1 text-xs text-desc">{{ $t('settings.common.api.apiDocUrl') }}</p>
			</div>
			<div>
				<n-input v-model:value="apiInfo.swagger_url" readonly> </n-input>
				<p class="mt-1 text-xs text-desc">{{ $t('settings.common.api.swaggerUrl') }}</p>
			</div>
		</div>

		<div>
			<label class="block text-sm font-medium mb-2"> {{ $t('settings.common.api.token') }} </label>
			<p class="text-desc mb-8px">{{ t('settings.common.api.secretNotice') }}</p>
			<p v-if="apiInfo.has_api_token && !issuedToken" class="mb-8px">
				{{ t('settings.common.api.tokenConfigured') }}
			</p>
			<n-input
				v-if="issuedToken"
				v-model:value="issuedToken"
				type="password"
				show-password-on="click"
				:readonly="true"
				class="font-mono text-sm">
			</n-input>
			<n-button
				class="mt-8px"
				:loading="regenerating"
				:disabled="regenerating"
				@click="onRegenerate"
				>{{ t('settings.common.api.regenerate') }}</n-button
			>
			<n-button v-if="issuedToken" class="mt-8px ml-8px" @click="issuedToken = ''">
				{{ t('settings.common.api.clearNewToken') }}
			</n-button>
		</div>
	</div>
</template>

<script lang="tsx" setup>
import { confirm } from '@/utils'
import { regenerateApiToken, setApiDocEnabled } from '@/api/modules/settings/common'
import { getSettingsStore } from '../store'

const { t } = useI18n()

const { apiInfo, getCommonConfig } = getSettingsStore()
const issuedToken = ref('')
const regenerating = ref(false)
let disposed = false

const onRegenerate = () => {
	confirm({
		title: t('settings.common.api.regenerate'),
		content: t('settings.common.api.regenerateWarning'),
		onConfirm: async () => {
			if (disposed || regenerating.value) return
			regenerating.value = true
			issuedToken.value = ''
			try {
				const result = await regenerateApiToken()
				if (disposed) return
				issuedToken.value = result.api_token
				apiInfo.value.has_api_token = true
			} finally {
				regenerating.value = false
			}
		},
	})
}

onBeforeUnmount(() => {
	disposed = true
	issuedToken.value = ''
})

const onUpdateEnabled = (val: boolean) => {
	confirm({
		title: val ? t('settings.common.api.confirm.enable') : t('settings.common.api.confirm.disable'),
		content: val
			? t('settings.common.api.confirm.enableContent')
			: t('settings.common.api.confirm.disableContent'),
		onConfirm: async () => {
			await setApiDocEnabled({ api_doc_enabled: val })
			getCommonConfig()
		},
	})
}

const handleClickHelp = () => {
	window.open('https://billionmail.com/start/api_usage_guide.html')
}
</script>

<style lang="scss" scoped></style>
