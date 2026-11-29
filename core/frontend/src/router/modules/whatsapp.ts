import type { RouteRecordRaw } from 'vue-router'
import { Layout } from '@/router/constant'
import { getVersionInfo } from '@/api/modules/settings'
import useWhatsAppStore from '@/store/modules/whatsapp'

const route: RouteRecordRaw = {
	path: '/whatsapp',
	component: Layout,
	meta: {
		key: 'whatsapp',
		title: 'WhatsApp',
		titleKey: 'layout.menu.whatsapp',
		requiresWhatsApp: true,
	},
	children: [
		{
			path: '/whatsapp',
			name: 'WhatsApp',
			component: () => import('@/views/whatsapp/entry.vue'),
			beforeEnter: async () => {
				const capability = useWhatsAppStore()
				try {
					capability.setVersion(await getVersionInfo())
				} catch {
					capability.unavailable()
				}
				// The guarded entry remains visible for an honest unavailable state;
				// its workspace and business requests mount only after server capability.
				return true
			},
		},
	],
}
export default route
