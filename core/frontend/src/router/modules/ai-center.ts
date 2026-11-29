import { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/ai-center',
	redirect: '/ai-center/research',
	name: 'AICenterLayout',
	component: Layout,
	meta: {
		key: 'ai-center',
		title: 'AI Center',
		titleKey: 'aiCenter.title',
		requiresAICenter: true,
	},
	children: [
		{
			path: '/ai-center',
			name: 'AICenter',
			redirect: '/ai-center/research',
			component: () => import('@/views/ai-center/index.vue'),
			children: [
				{
					path: 'research',
					name: 'SourcingResearch',
					meta: { title: '关键词搜客', titleKey: 'aiCenter.research', requiresSearch: true },
					component: () => import('@/views/ai-center/research/index.vue'),
				},
			],
		},
	],
}
export default route
