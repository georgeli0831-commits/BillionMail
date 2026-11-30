import { instance } from '@/api'
import i18n from '@/i18n'
import type { SettingsVersion } from '@/types/settings-version'
import { useUserStore } from '@/store'

const { t } = i18n.global

type VersionQuery = Record<string, string | number | boolean | undefined>
const pendingVersions = new Map<string, Promise<SettingsVersion>>()
const versionContext = (params?: VersionQuery) => {
	const { login } = useUserStore()
	return JSON.stringify([
		typeof window === 'undefined' ? '' : window.location.origin,
		instance.getUri({ url: '/settings/get_version', params }),
		instance.defaults.fetchOptions?.prefix,
		login.token,
		login.refresh_token,
		login.expire,
	])
}

export const getVersionInfo = (params?: VersionQuery): Promise<SettingsVersion> => {
	const query = params ? { ...params } : undefined
	const context = versionContext(query)
	const pending = pendingVersions.get(context)
	if (pending) return pending
	// Share only active requests in this login/source context; never cache capabilities.
	const request = instance
		.get<SettingsVersion, SettingsVersion>('/settings/get_version', { params: query })
		.then(version => {
			if (versionContext(query) !== context) throw new Error('Version request context changed')
			return version
		})
		.finally(() => {
			if (pendingVersions.get(context) === request) pendingVersions.delete(context)
		})
	pendingVersions.set(context, request)
	return request
}

export const getServiceList = () => {
	return instance.get('/docker_api/list')
}

export const restartService = (params: { container_id: string }) => {
	return instance.post('/docker_api/restart', params, {
		fetchOptions: {
			loading: t('settings.api.loading.restarting'),
			successMessage: true,
		},
	})
}

export const getServiceConfig = (params: { service_type: string }) => {
	return instance.post('/services/get_config', params)
}

export const saveServiceConfig = (params: { service_type: string; content: string }) => {
	return instance.post('/services/save_config', params, {
		fetchOptions: {
			loading: t('settings.api.loading.saving'),
			successMessage: true,
		},
	})
}
