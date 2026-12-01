import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import { createRequire } from 'node:module'
import { defaultFilters } from '../src/views/outreach/sourcing/state.ts'
import { taxonomyKey, taxonomyValues } from '../src/views/outreach/sourcing/taxonomy-state.ts'
import { copyFilters, searchSnapshot } from '../src/views/ai-center/research/state.ts'
import {
	acquisitionSnapshot,
	defaultChannelFilters,
} from '../src/views/whatsapp/acquisition/filter-state.ts'
import { suggestMapping } from '../src/views/outreach/sourcing/import-fields.ts'
const require = createRequire(import.meta.url)
const { parse, compileScript, compileTemplate } = require('vue/compiler-sfc')

test('new manual classifications survive independent AI and WhatsApp snapshots', () => {
	const filters = defaultFilters()
	filters.company_type_labels = ['Specialist culinary wholesaler']
	filters.industries = ['Culinary equipment']
	filters.purchase.products = ['Cream dispensers']
	const strategy = { id: 9, version: 3, status: 'active', name: 'Synthetic', config: { filters } }
	const search = searchSnapshot(strategy, filters, 20)
	const acquisition = acquisitionSnapshot(strategy, filters, defaultChannelFilters(), 20)
	filters.company_type_labels[0] = 'Changed'
	filters.industries[0] = 'Changed'
	filters.purchase.products[0] = 'Changed'
	for (const result of [search.filters, acquisition.input.filters]) {
		assert.equal(result.schema_version, 2)
		assert.deepEqual(result.company_type_labels, ['Specialist culinary wholesaler'])
		assert.deepEqual(result.industries, ['Culinary equipment'])
		assert.deepEqual(result.purchase.products, ['Cream dispensers'])
	}
})
test('copying an old strategy does not inject v2 properties into a v1 snapshot', () => {
	const filters = defaultFilters()
	filters.schema_version = 1
	delete filters.company_type_labels
	const before = JSON.stringify(filters)
	assert.equal(JSON.stringify(copyFilters(filters)), before)
	assert.equal('company_type_labels' in copyFilters(filters), false)
})
test('manual values normalize duplicate spelling without mapping custom types into standard codes', () => {
	assert.equal(taxonomyKey('Ｃｕｌｉｎａｒｙ  WHOLESALE'), 'culinary wholesale')
	assert.deepEqual(
		taxonomyValues(['Ｃｕｌｉｎａｒｙ  Wholesale', 'culinary wholesale', ' Bakery ']),
		['Culinary Wholesale', 'Bakery']
	)
	assert.deepEqual(taxonomyValues(null), [])
	assert.deepEqual(taxonomyValues('Manual custom type'), ['Manual custom type'])
	const mapped = suggestMapping(['Company', '自定义企业类型', 'Industry', 'Products'])
	assert.equal(mapped.company_type_label, 1)
	assert.equal(mapped.company_type, null)
	assert.equal(mapped.industry, 2)
	assert.equal(mapped.products, 3)
})
test('actual manual input and consuming Vue components compile without template errors', () => {
	for (const file of [
		'TaxonomyField.vue',
		'FiltersEditor.vue',
		'CompanyForm.vue',
		'CompanyEditor.vue',
		'CompanyInformation.vue',
	]) {
		const path = new URL(`../src/views/outreach/sourcing/${file}`, import.meta.url)
		const { descriptor, errors } = parse(fs.readFileSync(path, 'utf8'), { filename: file })
		assert.deepEqual(errors, [])
		const compiled = compileScript(descriptor, { id: 'taxonomy-test' })
		const template = compileTemplate({
			id: 'taxonomy-test',
			source: descriptor.template.content,
			filename: file,
			compilerOptions: { bindingMetadata: compiled.bindings },
		})
		assert.deepEqual(template.errors, [], file)
	}
})
