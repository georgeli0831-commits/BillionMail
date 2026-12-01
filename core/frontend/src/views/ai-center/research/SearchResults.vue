<template>
	<n-card :title="title" class="mb-16px">
		<n-empty
			v-if="!items.length"
			:description="
				unknown
					? '本页没有待核实记录；其他页可能仍有结果'
					: '本页没有符合条件的公司；可检查待核实记录或翻页'
			" />
		<n-card
			v-for="item in items"
			:key="item.company_id"
			size="small"
			class="mb-12px"
			:title="item.name">
			<template #header-extra
				><n-button text type="primary" @click="open(item.company_id)"
					>查看候选详情</n-button
				></template
			>
			<n-space
				><n-tag :type="unknown ? 'warning' : 'success'">{{ unknown ? '待核实' : '符合条件' }}</n-tag
				><n-tag size="small">{{
					roleOptions.find(role => role.value === item.entity_role)?.label || '身份待核实'
				}}</n-tag
				><n-tag v-if="item.domain_suppressed || item.contact_suppressed" type="error"
					>有禁止联系记录</n-tag
				></n-space
			>
			<p>
				{{ item.domain || '域名未知' }} ·
				{{ [item.country, item.state].filter(Boolean).join(' / ') || '地区未知' }} · 公司 v{{
					item.company_version
				}}
			</p>
			<p>
				客户类型：{{
					item.company_type_label ||
					companyTypeOptions.find(type => type.value === item.company_type)?.label ||
					'待核实'
				}}；记录状态：{{ statusLabel[item.company_status] || '待核实' }}；证据完整度
				{{ item.evidence_completeness }}%
			</p>
			<n-alert v-if="item.corpus_truncated" type="warning" class="mb-12px"
				>可搜索文本达到长度上限，未匹配不等于信息不存在；请展开条件与来源核实。</n-alert
			>
			<n-collapse
				><n-collapse-item
					:title="`查看 ${item.conditions.length} 项条件与来源`"
					name="conditions"
					display-directive="if"
					><condition-evidence :conditions="item.conditions" /></n-collapse-item
			></n-collapse>
		</n-card>
	</n-card>
	<company-detail
		:id="selectedID"
		v-model:show="showDetail"
		:strategies="[]"
		@changed="emit('changed')" />
</template>
<script setup lang="ts">
import type { SearchHit } from '@/types/sourcing-search'
import CompanyDetail from '@/views/outreach/sourcing/CompanyDetail.vue'
import { roleOptions, companyTypeOptions, statusLabel } from '@/views/outreach/sourcing/state'
import ConditionEvidence from './ConditionEvidence.vue'
defineProps<{ items: SearchHit[]; title: string; unknown?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const selectedID = ref(0),
	showDetail = ref(false)
function open(id: number) {
	selectedID.value = id
	showDetail.value = true
}
</script>
