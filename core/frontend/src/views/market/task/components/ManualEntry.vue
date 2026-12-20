<template>
	<div class="manual-entry">
		<div v-if="mode === 'single'" class="manual-fields">
			<label
				>邮箱
				<n-input
					ref="singleField"
					v-model:value="address"
					:disabled="disabled"
					placeholder="输入一个邮箱地址"
					autocomplete="off"
					:input-props="{ inputmode: 'email', autocapitalize: 'none', spellcheck: false }"
					@keydown.enter.prevent="onEnter" />
			</label>
			<label
				>联系人（选填）
				<n-input
					v-model:value="contact"
					:disabled="disabled"
					placeholder="联系人姓名"
					autocomplete="off"
					:maxlength="100"
					@keydown.enter.prevent="onEnter" />
			</label>
			<label
				>公司（选填）
				<n-input
					v-model:value="company"
					:disabled="disabled"
					placeholder="公司名称"
					autocomplete="off"
					:maxlength="180"
					@keydown.enter.prevent="onEnter" />
			</label>
		</div>
		<template v-else>
			<label for="manual-batch">批量输入邮箱</label>
			<n-input
				ref="batchField"
				v-model:value="batch"
				type="textarea"
				:autosize="{ minRows: 3, maxRows: 8 }"
				:input-props="{ id: 'manual-batch', autocapitalize: 'none', spellcheck: false }"
				:disabled="disabled"
				autocomplete="off"
				placeholder="每行一个邮箱，或用逗号、分号分隔" />
			<small>也可从表格直接复制邮箱、联系人、公司三列，按此顺序粘贴。</small>
		</template>
		<n-flex align="center">
			<n-button type="primary" :disabled="disabled || !pending" @click="add">
				{{ mode === 'single' ? '添加收件人' : '批量添加' }}
			</n-button>
			<n-button v-if="pending" :disabled="disabled" @click="reset">清空输入</n-button>
			<span>已添加 {{ rows.length }} / {{ AMANDA_SHEET_LIMIT }} 人</span>
			<n-button v-if="rows.length" text :disabled="disabled" @click="clearList"
				>清空手动名单</n-button
			>
		</n-flex>
		<p v-if="warning" role="alert">{{ warning }}</p>
		<p v-else-if="notice" role="status">{{ notice }}</p>
		<small v-if="pending">请先添加或清空当前输入，再保存名单。</small>
		<small
			>单个与批量添加共用这份手动名单，和导入表格分开。添加后自动勾选并核对发送记录及公司往来。保存名单只提交所选邮箱，姓名和公司用于本页个性化。</small
		>
	</div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { InputInst } from 'naive-ui'
import { AMANDA_SHEET_LIMIT, recipientAddress } from '../sheet-recipients'
const props = defineProps<{ mode: 'single' | 'batch'; disabled: boolean; rows: string[][] }>()
const emit = defineEmits<{ append: [rows: string[][]]; clear: [] }>()
const address = ref(''),
	contact = ref(''),
	company = ref(''),
	batch = ref('')
const singleField = ref<InputInst>()
const batchField = ref<InputInst>()
const notice = ref('')
const warning = ref('')
const pending = computed(() =>
	props.mode === 'single' ? !!(address.value || company.value || contact.value) : !!batch.value
)
watch(
	[address, contact, company, batch, () => props.mode],
	() => {
		notice.value = warning.value = ''
	},
	{ flush: 'sync' }
)
function reset() {
	if (props.mode === 'single') address.value = contact.value = company.value = ''
	else batch.value = ''
}
function clearList() {
	if (props.disabled) return
	notice.value = warning.value = ''
	emit('clear')
}
function focus() {
	if (props.mode === 'single') singleField.value?.focus()
	else batchField.value?.focus()
}
function onEnter(event: KeyboardEvent) {
	if (!event.isComposing) add()
}
function add() {
	if (props.disabled || !pending.value) return false
	warning.value = notice.value = ''
	const entries: string[][] = []
	const seen = new Set(props.rows.map(r => r[0].toLowerCase()))
	let duplicate = 0
	// No truncation. A rejected paste stays editable without changing existing selections.
	const raw = props.mode === 'single' ? address.value : batch.value
	if (raw.length > 640000) {
		warning.value = '粘贴内容过长，请拆分后添加。'
		return false
	}
	const source =
		props.mode === 'single'
			? [[address.value, contact.value, company.value]]
			: raw
					.split(/\r\n?|\n/)
					.filter(line => line.trim())
					.flatMap(line =>
						line.includes('\t')
							? [line.split('\t')]
							: line
									.split(/[,;，；、]/)
									.filter(s => s.trim())
									.map(s => [s])
					)
	if (!source.length || source.length > AMANDA_SHEET_LIMIT) {
		warning.value = '请一次输入 1 至 1000 个邮箱。'
		return false
	}
	for (const [i, fields] of source.entries()) {
		const email = recipientAddress(fields[0])
		const name = fields[1]?.trim() || ''
		const org = fields[2]?.trim() || ''
		if (!email) {
			warning.value = '第 ' + (i + 1) + ' 个邮箱格式不正确，请检查后再添加。'
			return false
		}
		if (
			fields.length > 3 ||
			name.length > 100 ||
			org.length > 180 ||
			[name, org].some(v => /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]|^['"]?[=+@-]/u.test(v))
		) {
			warning.value = '第 ' + (i + 1) + ' 项的联系人或公司格式不正确，请使用三列以内的纯文本。'
			return false
		}
		const key = email.toLowerCase()
		if (seen.has(key)) {
			duplicate++
			continue
		}
		seen.add(key)
		entries.push([email, name, org])
	}
	if (seen.size > AMANDA_SHEET_LIMIT) {
		warning.value = '手动名单最多 1000 人。本次未添加，请减少人数。'
		return false
	}
	if (entries.length) emit('append', entries)
	reset()
	notice.value =
		'新增 ' +
		entries.length +
		' 人' +
		(duplicate ? '，跳过 ' + duplicate + ' 个重复邮箱' : '') +
		'。'
	focus()
	return entries.length > 0
}
defineExpose({ pending, add, focus })
</script>
<style scoped>
.manual-entry,
.manual-fields,
.manual-fields label {
	display: grid;
	min-width: 0;
	gap: 8px;
}
.manual-fields {
	grid-template-columns: repeat(auto-fit, minmax(min(195px, 100%), 1fr));
}
.manual-entry small {
	color: var(--color-text-2);
}
.manual-entry p {
	margin: 0;
}
.manual-entry [role='alert'] {
	color: #b63d2b;
}
</style>
