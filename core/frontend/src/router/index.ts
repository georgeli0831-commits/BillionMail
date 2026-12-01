import { useGlobalStore, useUserStore } from '@/store'
import { setLanguage } from '@/i18n'
import { clearPendingRequests } from '@/api'
import router from '@/router/router'
import loadingBar from '@/config/loadingBar'
import { resolveAdminReturnUrl } from '@/utils/admin-return'

// Route white list
const whitePathList = ['/login']
const hasAdminReturn = Boolean(
	resolveAdminReturnUrl(
		import.meta.env.ADMIN_RETURN_URL,
		import.meta.env.ADMIN_RETURN_LOCAL_PREVIEW === true
	)
)

router.beforeEach(async (to, from, next) => {
	loadingBar.start()

	clearPendingRequests()

	const globalStore = useGlobalStore()

	// Set the language
	try {
		await globalStore.getLang()
		setLanguage(globalStore.lang)
	} catch {
		setLanguage(globalStore.lang)
	}

	// Check if the visited route exists in the registered routes
	const routeExists = to.matched.length > 0

	// If the route does not exist, go directly
	if (!routeExists) {
		next()
		return
	}

	const userStore = useUserStore()

	// User is logged in
	if (userStore.isLogin) {
		// If the visited route is in the white list, jump to the home page
		// A return from the N2O admin always re-checks the server session on
		// the login page, so a locally cached token cannot loop the redirect.
		if (to.path === '/login' && (hasAdminReturn || to.query.return_to)) {
			next()
		} else if (whitePathList.includes(to.path)) {
			next('/')
		} else {
			next()
		}
	} else if (whitePathList.includes(to.path)) {
		// If the visited route is in the white list, go directly
		next()
	} else {
		// Preserve an explicitly opened module when the shared workspace
		// session needs to be restored. Bare / uses the default admin landing.
		next({ path: '/login', query: { console_to: to.fullPath } })
	}
})

router.afterEach(() => {
	loadingBar.finish()
})

export default router
