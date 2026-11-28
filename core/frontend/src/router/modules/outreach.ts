import { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'

const route: RouteRecordRaw = {
	path: '/outreach',
	redirect: '/outreach/suppressions',
	name: 'OutreachLayout',
	component: Layout,
	meta: {
		key: 'outreach',
		title: 'Customer Development',
		titleKey: 'outreach.title',
		requiresSuppression: true,
	},
	children: [
		{
			path: '/outreach',
			name: 'Outreach',
			redirect: '/outreach/suppressions',
			component: () => import('@/views/outreach/index.vue'),
			children: [
				{
					path: 'suppressions',
					name: 'OutreachSuppressions',
					meta: { title: 'Do not contact', titleKey: 'outreach.suppressions.title' },
					component: () => import('@/views/outreach/suppressions/index.vue'),
				},
				{
					path: 'mcp',
					name: 'OutreachMcp',
					meta: { title: 'MCP connection', titleKey: 'outreach.mcp.title', requiresMCP: true },
					component: () => import('@/views/outreach/mcp/index.vue'),
				},
			],
		},
	],
}

export default route
