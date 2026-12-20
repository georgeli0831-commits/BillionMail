import type { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/mail-design',
	component: Layout,
	meta: { key: 'mail-design', title: 'Mail Design', titleKey: 'layout.menu.mailDesign' },
	children: [
		{
			path: '/mail-design',
			name: 'MailDesign',
			component: () => import('@/views/mail-design/index.vue'),
		},
	],
}

export default route
