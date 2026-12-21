import type { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/mail-drafts',
	component: Layout,
	meta: { key: 'mail-drafts', title: 'Mail Drafts', titleKey: 'layout.menu.mailDrafts' },
	children: [
		{
			path: '/mail-drafts',
			name: 'MailDrafts',
			component: () => import('@/views/mail-drafts/index.vue'),
		},
	],
}

export default route
