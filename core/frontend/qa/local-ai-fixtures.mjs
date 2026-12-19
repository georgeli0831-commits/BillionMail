import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import vm from 'node:vm'
import ts from 'typescript'
import * as vue from 'vue'
import { parse, compileScript } from 'vue/compiler-sfc'
const base = new URL('../src/views/', import.meta.url)
export async function moduleAt(path, imports) {
	const source = await fs.readFile(new URL(path, base), 'utf8')
	const output = ts.transpileModule(source, {
		compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
	}).outputText
	const exports = {}
	vm.runInNewContext(output, {
		exports,
		require: id => {
			assert.ok(id in imports, id)
			return imports[id]
		},
		...vue,
		AbortController,
		AbortSignal,
		console,
	})
	return exports
}
export async function componentAt(
	path,
	props,
	imports = {},
	globals = {},
	context = { expose() {}, emit() {} }
) {
	const source = await fs.readFile(new URL(path, base), 'utf8')
	const parsed = parse(source, { filename: path })
	assert.deepEqual(parsed.errors, [])
	const script = compileScript(parsed.descriptor, { id: path, inlineTemplate: false })
	const js = ts.transpileModule(script.content, {
		compilerOptions: {
			module: ts.ModuleKind.CommonJS,
			target: ts.ScriptTarget.ES2022,
			jsx: ts.JsxEmit.ReactJSX,
			jsxImportSource: 'vue',
		},
		fileName: 'component.tsx',
	}).outputText
	const exports = {}
	vm.runInNewContext(js, {
		exports,
		require: id => (id === 'vue' ? (imports.vue ?? vue) : imports[id]),
		...vue,
		onMounted() {},
		onUnmounted() {},
		...globals,
	})
	return exports.default.setup(props, context)
}
