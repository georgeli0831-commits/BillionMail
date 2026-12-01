<template>
	<n-alert type="info" class="mb-16px"
		>预计新增 {{ preview.new_count }}、复用 {{ preview.reused_count }}、待审
		{{ preview.review_count }}、冲突
		{{
			preview.conflict_count
		}}。提交时会再次查重；只有同策略、同版本且完整资料一致才复用，不覆盖人工修订或联系许可。</n-alert
	>
	<n-alert v-if="preview.errors.length" type="error" class="mb-16px"
		>共 {{ preview.errors_total }} 条校验错误<span v-if="preview.errors_truncated"
			>（仅展示前 100 条）</span
		>；不会跳过错误后悄悄导入。请修正源文件或映射后重新预览。
		<p v-for="item in preview.errors" :key="`${item.row}-${item.code}`">
			客户端声明第 {{ item.row }} 行：{{ errorLabel[item.code] || '该行不符合导入规则' }}
		</p></n-alert
	>
	<n-alert v-if="preview.suppressed_rows.length" type="warning" class="mb-16px"
		>客户端声明第
		{{ preview.suppressed_rows.join('、') }}
		行命中禁止联系规则。只能保留候选资料，不能确认入库或发信；服务端仍会在每次入库时重新核对。</n-alert
	>
	<n-alert v-if="preview.duplicate_suggestions.length" type="warning" class="mb-16px"
		>发现
		{{ preview.duplicate_suggestions.length }}
		项相似记录；完整一致的重复行会复用，其他疑似项进入待审核。
		<p v-for="(item, index) in preview.duplicate_suggestions.slice(0, 20)" :key="index">
			第 {{ item.row }} 行 ↔
			{{ item.other_row ? `第 ${item.other_row} 行` : `候选 #${item.company_id}` }} ·
			{{ duplicateLabel[item.reason] || '名称或域名相似' }}
		</p></n-alert
	>
	<p v-if="preview.duplicate_suggestions_truncated" class="text-secondary">
		相似建议较多，仅返回前 100 项；导入后仍可在公司详情查看建议。
	</p>
	<details v-if="preview.actions?.length" class="mb-16px">
		<summary>查看逐行查重处理计划（提交时复核）</summary>
		<p v-for="item in preview.actions" :key="item.row">
			第 {{ item.row }} 行：{{ actionNames[item.disposition] || item.disposition }} ·
			{{ actionReasons[item.reason] || item.reason
			}}<span v-if="item.company_id"> · 公司 #{{ item.company_id }}</span>
		</p>
	</details>
	<n-data-table
		:columns="columns"
		:data="preview.samples"
		:scroll-x="700"
		:row-key="row => row.row" />
	<p class="text-secondary">
		共 {{ preview.count }} 条，以上最多展示 20 条。行号及原文件 SHA256
		均为客户端声明；服务器另行计算规范数据哈希。预览没有写入候选公司。
	</p>
	<details>
		<summary>查看哈希记录</summary>
		<p class="break-all">客户端声明文件 SHA256：{{ preview.client_declared_sha256 }}</p>
		<p class="break-all">服务器规范数据 SHA256：{{ preview.canonical_payload_sha256 }}</p>
	</details>
</template>
<script setup lang="ts">
import type { DataTableColumns } from 'naive-ui'
import type { ImportPreview } from '@/types/sourcing'
defineProps<{ preview: ImportPreview }>()
const columns: DataTableColumns<ImportPreview['samples'][number]> = [
	{ key: 'row', title: '客户端声明行号', width: 140 },
	{ key: 'name', title: '公司名称', minWidth: 200, render: row => row.company.name },
	{ key: 'domain', title: '企业域名', minWidth: 180, render: row => row.company.domain || '未知' },
	{
		key: 'email',
		title: '邮箱（未验证）',
		minWidth: 200,
		render: row => row.email || '未提供，仍可保留候选',
	},
]
const errorLabel: Record<string, string> = {
	invalid_row_fields:
		'公司、邮箱、电话、WhatsApp 链接或来源格式无效，请检查映射。电话须有显式国际码，WhatsApp 须为官方 HTTPS 链接；来源网址须为 HTTPS 且对应值非空。不要推断缺失国际码，可先取消电话列映射保留公司资料。',
	invalid_company: '公司字段无效',
	invalid_email: '邮箱格式无效',
	invalid_source: '来源格式无效',
	missing_name: '缺少公司名称',
	invalid_row: '该行长度或列数无效',
	invalid_mapping: '列映射无效',
}
const actionNames: Record<string, string> = {
	new: '新增候选',
	reused: '复用已有资料',
	review: '进入待审核',
}
const actionReasons: Record<string, string> = {
	new_candidate: '未发现相同资料',
	same_strategy_complete_content: '同策略、同版本且规范完整内容一致',
	similar_identity_different_complete_content:
		'名称或域名相近，但国家、身份、联系人或其他完整字段存在差异',
	suppressed_candidate: '命中禁止联系，仅保留候选资料',
}
const duplicateLabel: Record<string, string> = {
	same_domain: '同域名',
	same_name_state: '同名称与州 / 省',
	same_normalized_name_and_state: '同名称与州 / 省',
}
</script>
