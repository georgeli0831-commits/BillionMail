<template>
	<n-layout-sider
		collapse-mode="width"
		:collapsed="isCollapse"
		:width="200"
		:collapsed-width="64"
		:content-style="{
			display: 'flex',
			flexDirection: 'column',
			height: '100%',
			overflow: 'hidden',
		}">
		<a
			v-if="adminReturnUrl"
			:href="adminReturnUrl"
			class="admin-return"
			:class="{ collapse: isCollapse }"
			:aria-label="t('layout.header.backToAdmin')"
			:title="t('layout.header.backToAdmin')"
			rel="noreferrer">
			<span aria-hidden="true">←</span>
			<span v-show="!isCollapse">{{ t('layout.header.backToAdmin') }}</span>
		</a>
		<!-- 应用标志和名称 -->
		<div class="app-logo" :class="{ collapse: isCollapse }">
			<a href="/">
				<img class="icon" src="/okwhip-mark.svg" alt="OK Whip" width="52" height="33" />
				<span v-show="!isCollapse" class="app-name">OK Whip</span>
			</a>
		</div>

		<!-- 导航菜单 -->
		<div class="nav-section">
			<n-menu
				:value="activeMenuKey"
				:collapsed="isCollapse"
				:collapsed-width="64"
				:options="menuOptions"
				:root-indent="24"
				@update:value="handleUpdateMenu">
			</n-menu>
		</div>
		<!-- 退出登录 -->
		<div class="footer-section">
			<n-menu
				value=""
				:collapsed="isCollapse"
				:collapsed-width="64"
				:options="logoutOptions"
				:root-indent="24"
				@update:value="handleUpdateMenu">
			</n-menu>
		</div>
	</n-layout-sider>
</template>

<script lang="tsx" setup>
import { VNodeChild } from 'vue'
import { MenuOption } from 'naive-ui'
import { storeToRefs } from 'pinia'
import { RouterLink } from 'vue-router'
import { useMenuStore, useGlobalStore, useUserStore } from '@/store'
import { menuList } from '@/router/router'
import useSuppressionStore from '@/store/modules/suppression'
import useAICenterStore from '@/store/modules/ai-center'
import useWhatsAppStore from '@/store/modules/whatsapp'
import { resolveAdminReturnUrl } from '@/utils/admin-return'
import { inbox, startInbox } from '@/views/mail-replies/inbox'

const { t } = useI18n()
const adminReturnUrl = resolveAdminReturnUrl(
	import.meta.env.ADMIN_RETURN_URL,
	import.meta.env.ADMIN_RETURN_LOCAL_PREVIEW === true
)

const route = useRoute()

const menuStore = useMenuStore()
const userStore = useUserStore()
const globalStore = useGlobalStore()
const suppressionStore = useSuppressionStore()
const aiCenterStore = useAICenterStore()
const whatsappStore = useWhatsAppStore()

const { isCollapse } = storeToRefs(globalStore)

// 当前菜单名称
const activeMenuKey = computed(() => {
	return String(route.meta?.key || '')
})

// 路由菜单
const routerMenus = computed(() => {
	return menuStore.menuList.filter(route => route.meta && !route.meta.hidden &&
		(!route.meta.requiresSuppression || suppressionStore.enabled) &&
		(!route.meta.requiresAICenter || aiCenterStore.enabled) &&
		(!route.meta.requiresWhatsApp || whatsappStore.enabled))
})

// 导航菜单选项
const menuOptions = computed(() => {
	return routerMenus.value.map(route => {
		const name = String(route.children?.[0]?.name || '')
		const key = String(route.meta?.key || '')
		const titleKey = String(route.meta?.titleKey || '')
		const title = titleKey ? t(titleKey) : String(route.meta?.title || '')
		return {
			key,
			label: () => renderLabel(name, title, key),
			icon: () => renderIcon(key),
		}
	})
})

const logoutOptions = ref<MenuOption[]>([
	{
		key: 'logout',
		label: () => <span class="ml-10px">{t('layout.menu.logout')}</span>,
		icon: () => renderIcon('logout'),
	},
])

const unreadBadge = () => {
	const count = inbox.value?.unread
	if (!count) return null
	return (
		<span class="mail-unread" aria-label={count + ' 封未读邮件'} title={count + ' 封未读邮件'}>
			{count > 999 ? '999+' : count}
		</span>
	)
}
const renderLabel = (name: string, title: string, key: string) => {
	if (key === 'mail-drafts' && isCollapse.value) return <span>{title}</span>
	return (
		<RouterLink class="flex items-center" to={{ name }}>
			<span>{title}</span>
			{key === 'mail-replies' && !isCollapse.value && unreadBadge()}
		</RouterLink>
	)
}

const iconMap: Record<string, VNodeChild> = {
	overview: <i class="i-mdi-web"></i>,
	market: <i class="i-mdi-email-fast-outline"></i>,
	'mail-drafts': (
		<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
			<path d="M11 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-6" />
			<path d="m17 3 4 4-10 10-5 1 1-5L17 3Zm-2 2 4 4" />
		</svg>
	),
	'mail-replies': <i class="i-mdi-message-reply-outline"></i>,
	'mail-design': <svg aria-hidden="true" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="2"/><path d="M3 9h18M10 9v12m3-8h5m-5 4h3"/></svg>,
	api: <i class="i-mdi-chart-line"></i>,
	contacts: <i class="i-mdi-user-multiple-outline"></i>,
	domain: <i class="i-mdi-web"></i>,
	mailbox: <i class="i-custom:mailbox"></i>,
	smtp: <i class="i-custom:smtp"></i>,
	settings: <i class="i-mdi-settings-outline"></i>,
	template: <i class="i-mdi-settings-outline"></i>,
	logs: <i class="i-icon-park-outline:log"></i>,
	outreach: <i class="i-mdi-account-search-outline"></i>,
	'ai-center': <i class="i-mdi-creation"></i>,
	whatsapp: <i class="i-mdi-whatsapp"></i>,
	logout: <i class="i-mdi-logout"></i>,
}

const renderIcon = (key: string) => {
	if (key === 'mail-drafts' && isCollapse.value)
		return (
			<RouterLink to="/mail-drafts" class="draft-nav-link" aria-label={t('layout.menu.mailDrafts')}>
				{iconMap[key]}
			</RouterLink>
		)
	if (key === 'mail-replies' && isCollapse.value)
		return <span class="mail-icon">{iconMap[key]}{unreadBadge()}</span>
	return iconMap[key]
}

const handleUpdateMenu = (key: string) => {
	if (key === 'logout') {        
		userStore.logout()
	}
	if (key === 'webmail') {
		const route = routerMenus.value.find(item => item.meta?.key === 'webmail')
		if (route) {
			const href = String(route.meta?.href)
			window.open(href)
		}
	}
}

let stopInbox: (() => void) | undefined
onMounted(() => {
	menuStore.setMenuList(menuList)
	stopInbox = startInbox(() => userStore.isLogin ? userStore.login.token : '')
})
onUnmounted(() => stopInbox?.())
</script>

<style lang="scss" scoped>
.n-layout-sider {
	box-shadow: 0 4px 6px -1px rgb(0 0 0 / 0.1);
	z-index: 1010;
}

.admin-return {
	display: flex;
	align-items: center;
	gap: 8px;
	min-height: 44px;
	padding: 10px 24px;
	border-bottom: 1px solid var(--color-border-1);
	color: var(--color-text-2);
	font-size: 14px;
	text-decoration: none;

	&.collapse { justify-content: center; padding-inline: 12px; }
	&:hover { text-decoration: underline; }
	&:focus-visible { outline: 2px solid currentColor; outline-offset: -4px; }
}

.app-logo {
	display: flex;
	padding: 16px 24px;
	border-bottom: 1px solid var(--color-border-1);
	transition: all 0.3s ease;

	&.collapse {
		justify-content: center;
		padding: 16px 0;
	}

	a {
		display: flex;
		align-items: center;
		gap: 10px;
	}

	.icon {
		width: 52px;
		height: 33px;
		object-fit: contain;
	}
	
	.app-name {
		font-size: 19px;
		font-weight: bold;
		color: var(--color-text-5);
	}
}

.nav-section {
	flex: 1;
	overflow: auto;
}

.nav-section :deep(.draft-nav-link) {
	display: inline-flex;
	flex: none;
	align-items: center;
	justify-content: center;
	width: 44px;
	height: 44px;
	color: inherit;
}

.nav-section :deep(.mail-unread) {
	display: inline-block;
	margin-left: 8px;
	padding: 0 5px;
	min-width: 18px;
	line-height: 18px;
	border-radius: 12px;
	font-size: 11px;
	font-weight: 700;
	text-align: center;
	color: white;
	background-color: #c62439;
}
.nav-section :deep(.mail-icon) {
	display: inline-flex;
	position: relative;
	.mail-unread {
		position: absolute;
		top: -10px;
		right: -12px;
	}
}

.footer-section {
	border-top: 1px solid var(--color-border-1);
	transition: all 0.3s ease;
}

.n-menu {
	--n-item-height: 48px;
	--n-font-size: 14px;
	padding: 16px 0;

	:deep(.n-menu-item) {
		margin-top: 0;
		margin-bottom: 8px;

		&:last-of-type {
			margin-bottom: 0;
		}

		.n-menu-item-content {
			padding-right: 24px;
			line-height: 24px;
		}
	}
}
</style>
