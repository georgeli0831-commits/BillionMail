<template>
	<section class="company-history" aria-label="已选邮箱的公司往来">
		<p v-if="!companies" role="status">公司往来暂时无法核对，请重新核对。</p>
		<template v-else>
			<p role="status">
				<strong>公司往来</strong> · 已关联 {{ linked.length }} 家
				<span v-if="ambiguous.length">
					· {{ ambiguous.length }} 个邮箱关联多家公司，需人工核对</span
				>
				<span v-if="unknown"> · {{ unknown }} 个邮箱未关联</span>
			</p>
			<details v-if="ambiguous.length">
				<summary>查看需核对的邮箱</summary>
				<p>{{ ambiguous.join('、') }}</p>
			</details>
			<ul v-if="linked.length">
				<li v-for="item in linked" :key="item.info.company_id">
					<n-button size="small" secondary @click="open(item.info.company_id)"
						>公司 #{{ item.info.company_id }} · 查看资料及备注</n-button
					>
					<bdi>{{ item.emails.join('、') }}</bdi>
					<span>分组标记 · {{ labels(item.info) }} · 负责人 · {{ owner(item.info) }}</span>
					<span>最近往来 · {{ latest(item.info) }}</span>
				</li>
			</ul>
			<details v-if="linked.length">
				<summary>分组标记与负责人如何维护</summary>
				<p>
					按客户库已关联的邮箱汇总 Amanda
					的收发记录和本人分组。分组标记仅供核对，未标记不代表没有询盘或报价。
				</p>
				<p>
					可在「客户分组」新建「负责人 ·
					姓名」并加入对应联系人。打开公司资料，在「修改公司信息」中维护备注。已入库的公司只读。
				</p>
			</details>
			<small v-else>仅按客户库已有的邮箱关联核对，未匹配不代表没有联系。</small>
			<CompanyDetail
				:id="companyID"
				v-model:show="show"
				:strategies="[]"
				text-only-whats-app-links />
		</template>
	</section>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import type { CompanyHistoryEntry } from '../send-history'
import type { GroupInfo } from '@/views/mail-groups/groups'
import CompanyDetail from '@/views/outreach/sourcing/CompanyDetail.vue'

const props = defineProps<{
	selected: Set<string>
	companies?: Map<string, CompanyHistoryEntry>
	groups?: GroupInfo[]
}>()
const show = ref(false)
const companyID = ref(0)
function open(id: number) {
	companyID.value = id
	show.value = true
}
const linked = computed(() => {
	const byID = new Map<number, { info: CompanyHistoryEntry; emails: string[] }>()
	for (const email of props.selected) {
		const info = props.companies?.get(email)
		if (!info?.company_id) continue
		const existing = byID.get(info.company_id)
		if (existing) existing.emails.push(email)
		else byID.set(info.company_id, { info, emails: [email] })
	}
	return [...byID.values()].sort((a, b) => priority(b.info) - priority(a.info))
})
const ambiguous = computed(() =>
	[...props.selected].filter(email => props.companies?.get(email)?.company_id === 0)
)
const unknown = computed(
	() => [...props.selected].filter(email => !props.companies?.has(email)).length
)
function priority(info: CompanyHistoryEntry) {
	const flagged =
		info.deal_group ||
		info.returning_group ||
		info.quoted_group ||
		info.inquiry_group ||
		info.owner_conflict
	return (flagged ? 2 : 0) + (info.sent_at || info.received_at ? 1 : 0)
}
function labels(info: CompanyHistoryEntry) {
	return (
		[
			info.inquiry_group && '官网询盘',
			info.quoted_group && '已报价',
			info.deal_group && '已成交',
			info.returning_group && '老客户',
		]
			.filter(Boolean)
			.join('、') || '未见询盘、报价或成交标记'
	)
}
function owner(info: CompanyHistoryEntry) {
	if (info.owner_conflict) return '多个分组标记，请核对'
	if (!info.owner_group) return '未标记'
	const group = props.groups?.find(
		g => g.id === info.owner_group && g.version === info.owner_version
	)
	const prefix = '负责人 · '
	return (
		(group?.name.startsWith(prefix) && group.name.slice(prefix.length).trim()) || '分组信息待核实'
	)
}
function latest(info: CompanyHistoryEntry) {
	const received = info.received_at || 0
	const sent = info.sent_at || 0
	const date = Math.max(received, sent)
	if (!date) return '未查到收发记录'
	return (
		(received >= sent ? '收到来信' : '发件已受理') +
		' · ' +
		new Date(date * 1000).toLocaleString('zh-CN')
	)
}
</script>
<style scoped>
.company-history {
	display: grid;
	gap: 6px;
	min-width: 0;
	overflow-wrap: anywhere;
	border-inline-start: 3px solid var(--color-primary, #26716a);
	padding-inline-start: 12px;
	margin-block: 8px;
}
p,
ul {
	margin: 0;
}
ul,
details p {
	padding: 0;
	max-height: 220px;
	overflow: auto;
}
summary {
	cursor: pointer;
}
li {
	display: grid;
	gap: 4px;
	justify-items: start;
	padding-block: 8px;
}
li + li {
	border-top: 1px solid var(--n-border-color, #ddd);
}
small {
	color: var(--color-text-2);
}
</style>
