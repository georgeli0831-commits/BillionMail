import { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/settings',
	name: 'SettingsLayout',
	redirect: '/settings/common',
	meta: { sort: 9, key: 'settings', title: 'Settings', titleKey: 'layout.menu.settings' },
	component: Layout,
	children: [
		{
			path: '/settings',
			name: 'Settings',
			redirect: '/settings/common',
			component: () => import('@/views/settings/index.vue'),
			children: [
				{
					path: 'common',
					name: 'SettingsCommon',
					meta: { title: 'Common', titleKey: 'layout.menu.common' },
					component: () => import('@/views/settings/common/index.vue'),
				},
				{
					path: 'service',
					name: 'SettingsService',
					meta: { title: 'Service', titleKey: 'layout.menu.service' },

					component: () => import('@/views/settings/service/index.vue'),
				},
				{
					path: 'bcc',
					name: 'SettingsBcc',
					meta: { title: 'BCC', titleKey: 'layout.menu.bcc' },
					component: () => import('@/views/settings/bcc/index.vue'),
				},
				{
					path: 'forward',
					name: 'SettingsForward',
					meta: { title: 'Forward', titleKey: 'layout.menu.forward' },
					component: () => import('@/views/settings/forward/index.vue'),
				},
				{
					path: 'ai-model',
					name: 'AiModel',
					meta: { title: 'AI Model', titleKey: 'settings.aiModel.title' },
					component: () => import('@/views/settings/ai-model/index.vue'),
				},
				{
					path: 'search',
					name: 'SettingsSearch',
					meta: { title: 'Search and Prospecting APIs', titleKey: 'settings.search.tab' },
					component: () => import('@/views/settings/search/index.vue'),
				},
				{
					path: 'account-security',
					name: 'SettingsAccountSecurity',
					meta: { title: 'Account security', titleKey: 'settings.accountSecurity.tab' },
					component: () => import('@/views/settings/account-security/index.vue'),
				},
				{
					path: 'mail-provider',
					name: 'SettingsMailProvider',
					meta: { title: 'HTTPS email provider', titleKey: 'settings.mailProvider.tab' },
					component: () => import('@/views/settings/mail-provider/index.vue'),
				},
				{
					path: 'send-queue',
					name: 'SendQueue',
					meta: { title: 'Send Queue', titleKey: 'overview.sendQueue.title' },
					component: () => import('@/views/settings/send-queue/index.vue'),
				},
			],
		},
		{
			path: 'rspamd',
			name: 'SettingsRspamd',
			meta: { title: 'Rspamd', titleKey: '', hidden: true },
			component: () => import('@/views/settings/rspamd/index.vue'),
		},
	],
}

export default route
