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
					path: 'batches',
					name: 'OutreachBatches',
					meta: {
						title: '来源批次',
						titleKey: 'outreach.sourcing.batches',
						requiresSourcing: true,
					},
					component: () => import('@/views/outreach/sourcing/batches.vue'),
				},
				{
					path: 'strategies',
					name: 'OutreachStrategies',
					meta: {
						title: '开发策略',
						titleKey: 'outreach.sourcing.strategies',
						requiresSourcing: true,
					},
					component: () => import('@/views/outreach/sourcing/strategies.vue'),
				},
				{
					path: 'companies',
					name: 'OutreachCompanies',
					meta: {
						title: '候选公司',
						titleKey: 'outreach.sourcing.companies',
						requiresSourcing: true,
					},
					component: () => import('@/views/outreach/sourcing/companies.vue'),
				},
				{
					path: 'imports',
					name: 'OutreachImports',
					meta: {
						title: '数据导入',
						titleKey: 'outreach.sourcing.imports',
						requiresSourcing: true,
					},
					component: () => import('@/views/outreach/sourcing/imports.vue'),
				},
				{
					path: 'review',
					name: 'OutreachReview',
					props: { defaultStatus: 'review' },
					meta: { title: '待审核', titleKey: 'outreach.sourcing.review', requiresSourcing: true },
					component: () => import('@/views/outreach/sourcing/companies.vue'),
				},
				{
					path: 'prospects',
					name: 'OutreachProspects',
					props: { defaultStatus: 'approved' },
					meta: {
						title: '潜客台账',
						titleKey: 'outreach.sourcing.prospects',
						requiresSourcing: true,
					},
					component: () => import('@/views/outreach/sourcing/companies.vue'),
				},
				{
					path: 'audit',
					name: 'OutreachAudit',
					meta: { title: 'AI 审查客户数据', titleKey: 'outreach.audit.title', requiresSourcing: true },
					component: () => import('@/views/outreach/audit/index.vue'),
				},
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
