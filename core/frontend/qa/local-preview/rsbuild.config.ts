// Local synthetic preview only. This is never the production build config.
import { defineConfig } from '@rsbuild/core'
import original from '../../rsbuild.config'

const port = Number(process.env.U3_PREVIEW_PORT || 4360)
if (!Number.isInteger(port) || port < 1024 || port > 65535) throw new Error('Invalid preview port')
const origin = `http://127.0.0.1:${port}`

export default defineConfig({
	...original,
	plugins: original.plugins?.filter(plugin => !plugin?.name?.includes('basic-ssl')),
	source: {
		...original.source,
		define: {
			...original.source?.define,
			'import.meta.env': JSON.stringify({
				SERVER: { https: false, address: origin, host: '127.0.0.1' },
				API_URL_PREFIX: '',
				ADMIN_RETURN_URL: 'http://127.0.0.1:4350/admin/overview',
				ADMIN_RETURN_LOCAL_PREVIEW: true,
				DEV: false,
			}),
		},
	},
	server: { host: '127.0.0.1', port, https: false, proxy: {} },
	output: { ...original.output, distPath: { root: 'dist-local-preview' } },
})
