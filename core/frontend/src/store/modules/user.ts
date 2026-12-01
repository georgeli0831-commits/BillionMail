import { defineStore } from 'pinia'
import { confirm, Message } from '@/utils'
import { logout as logoutApi } from '@/api/modules/user'
import { logoutWorkspaceSession } from '@/api/modules/okwhip-auth'
import i18n from '@/i18n'
import router from '@/router'

export default defineStore(
	'UserStore',
	() => {
		const { t } = i18n.global

		const login = ref({
			token: '', // Token
			refresh_token: '', // Refresh Token
			ttl: 0, // Token valid time/second
			expire: 0, // Token expiration time
		})

		/**
		 * @description Determine if the user is logged in
		 */
		const isLogin = computed(() => {
			return login.value.token && login.value.expire > Date.now()
		})

		/**
		 * @description Set user login information
		 * @param userVal
		 */
		const setLoginInfo = (userVal: { token: string; refresh_token: string; ttl: number }) => {
			login.value.token = userVal.token
			login.value.refresh_token = userVal.refresh_token
			login.value.ttl = userVal.ttl
			login.value.expire = userVal.ttl * 1000 + Date.now()
		}

		const resetLoginInfo = () => {
			login.value.token = ''
			login.value.refresh_token = ''
			login.value.ttl = 0
			login.value.expire = 0
		}

		const logout = () => {
			confirm({
				title: t('user.logout.title'),
				content: t('user.logout.content'),
				onConfirm: async () => {
					// Shared workspace session first: it needs no Bearer token. A
					// revocation failure is reported and the session is kept.
					const workspace = await logoutWorkspaceSession()
					if (workspace === 'failed') {
						Message.error(t('user.logout.failed'), { close: true })
						return
					}
					if (workspace === 'ok') {
						resetLoginInfo()
						router.push('/login')
						return
					}
					try {
						await logoutApi()
					} catch {
						// Explicit local logout must complete even if the server cannot revoke the session.
					} finally {
						resetLoginInfo()
						router.push('/login')
					}
				},
			})
		}

		return {
			login,
			isLogin,
			logout,
			setLoginInfo,
			resetLoginInfo,
		}
	},
	{
		persist: {
			pick: ['login'],
		},
	}
)
