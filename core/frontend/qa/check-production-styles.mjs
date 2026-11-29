import { readdirSync, readFileSync } from 'node:fs'
import path from 'node:path'

// Check emitted CSS, not build exit status: a misplaced virtual uno.css module
// can compile successfully while dropping the original console's entire layer.
const baseline = JSON.parse(
	readFileSync(new URL('./production-style-baseline.json', import.meta.url), 'utf8')
)
const output = path.resolve(process.argv[2] || 'dist')
function cssFiles(directory) {
	return readdirSync(directory, { withFileTypes: true }).flatMap(entry => {
		const file = path.join(directory, entry.name)
		return entry.isDirectory()
			? cssFiles(file)
			: entry.isFile() && file.endsWith('.css')
				? [file]
				: []
	})
}
const escape = value => value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
try {
	const files = cssFiles(output)
	const css = files.map(file => readFileSync(file, 'utf8')).join('\n')
	const missing = baseline.required_selectors.filter(
		selector => !new RegExp(`${escape(selector)}(?=[\\s,{.:#[>+~])`).test(css)
	)
	const icons = new Set(css.match(/\.i-[A-Za-z0-9_\\:-]+/g) || [])
	const mdi = [...icons].filter(selector => selector.startsWith('.i-mdi-'))
	const result = {
		css_files: files.length,
		checked_selectors: baseline.required_selectors.length,
		icon_selectors: icons.size,
		mdi_selectors: mdi.length,
		missing_selectors: missing,
	}
	console.log(JSON.stringify(result, null, 2))
	if (!files.length || missing.length) process.exitCode = 1
} catch (error) {
	console.error('Production style check could not read the built CSS:', error.message)
	process.exitCode = 1
}
