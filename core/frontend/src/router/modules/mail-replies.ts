import type { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/mail-replies',
	component: Layout,
	meta: { key: 'mail-replies', title: 'Mail Replies', titleKey: 'layout.menu.mailReplies' },
	children: [
		{
			path: '/mail-replies',
			name: 'MailReplies',
			component: () => import('@/views/mail-replies/index.vue'),
		},
	],
}

export default route
