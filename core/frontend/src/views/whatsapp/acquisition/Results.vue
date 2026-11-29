<template>
	<n-card
		:title="unknown ? '待核实：条件未知或来源不足' : '符合筛选条件的候选公司'"
		class="mb-16px">
		<n-empty
			v-if="!items.length"
			:description="
				unknown
					? '本页没有待核实记录，可继续翻页查看'
					: '本页没有符合条件的记录，请查看未知项或调整筛选'
			" />
		<n-card
			v-for="item in items"
			:key="item.company_id"
			:title="item.name"
			size="small"
			class="mb-12px">
			<template #header-extra
				><n-button :disabled="busy" @click="open(item.company_id)">查看公司详情</n-button></template
			>
			<n-space
				><n-tag :type="unknown ? 'warning' : 'success'">{{ unknown ? '待核实' : '符合条件' }}</n-tag
				><n-tag v-if="item.domain_suppressed || item.company_status === 'excluded'" type="error"
					>公司禁止联系</n-tag
				><n-tag v-if="item.contact_suppressed" type="warning">邮箱渠道存在禁联记录</n-tag
				><n-tag>{{ statusLabel[item.company_status] || '阶段待核对' }}</n-tag></n-space
			>
			<p>
				{{ item.domain || '公司域名未知' }} ·
				{{ [item.country, item.state].filter(Boolean).join(' / ') || '地区未知' }} · 公司快照 v{{
					item.company_version
				}}
			</p>
			<p>
				人工身份 {{ item.identities_total }} 个；未完成待办 {{ item.followup.open_count }} 个，逾期
				{{ item.followup.overdue_count }} 个，已完成 {{ item.followup.done_count }} 个。
			</p>
			<n-alert v-if="item.corpus_truncated" type="warning" class="mb-12px"
				>可搜索文本达到长度上限，未出现的关键词不代表信息不存在，请查看对应条件与来源。</n-alert
			>
			<n-collapse
				><n-collapse-item
					:title="`查看 ${item.conditions.length} 项筛选条件与证据`"
					name="conditions"
					><conditions :conditions="item.conditions" /></n-collapse-item
				><n-collapse-item
					:title="`查看 ${item.identities.length} 个已关联人工身份`"
					name="identities"
					><p v-if="!item.identities.length">暂无已关联人工身份。不根据号码或链接自动生成身份。</p>
					<p v-for="identity in item.identities" :key="identity.id">
						{{ identity.display_name }} · v{{ identity.version }} ·
						{{ identity.blocked ? '本渠道禁联' : consentLabels[identity.consent_status] }} ·
						人工登记，未平台核验
					</p>
					<p v-if="item.identities_total > item.identities.length">
						仅显示部分身份，全部记录请在沟通工作台查看。
					</p></n-collapse-item
				></n-collapse
			>
			<n-divider />
			<public-contacts
				:result="item.channel_contacts"
				:busy="busy"
				@prepare="prepare(item, $event)" />
			<n-divider />
			<n-button
				type="primary"
				:disabled="busy || item.domain_suppressed || item.company_status === 'excluded'"
				@click="emit('research', item)"
				>AI 补充 WhatsApp 资料</n-button
			>
			<p class="text-secondary">
				只选择公司并打开核对表单，启动研究需另行确认参数。转入沟通工作台也须业主手动确认，不会自动创建账号或同意。
			</p>
		</n-card>
	</n-card>
	<company-detail
		:id="selectedID"
		v-model:show="showDetail"
		:strategies="[]"
		text-only-whats-app-links
		@changed="emit('changed')" />
</template>
<script setup lang="ts">
import type {
	AcquisitionHit,
	PublicChannelContact,
	ChannelTransferSelection,
} from '@/types/whatsapp-acquisition'
import CompanyDetail from '@/views/outreach/sourcing/CompanyDetail.vue'
import { statusLabel } from '@/views/outreach/sourcing/state'
import { consentLabels } from '../state'
import Conditions from './Conditions.vue'
import PublicContacts from './PublicContacts.vue'
defineProps<{ items: AcquisitionHit[]; busy: boolean; unknown?: boolean }>()
const emit = defineEmits<{
	changed: []
	research: [hit: AcquisitionHit]
	transfer: [selection: ChannelTransferSelection]
}>()
const selectedID = ref(0),
	showDetail = ref(false)
function open(id: number) {
	selectedID.value = id
	showDetail.value = true
}
function prepare(item: AcquisitionHit, contact: PublicChannelContact) {
	emit('transfer', {
		company_id: item.company_id,
		company_version: item.company_version,
		company_name: item.name,
		contact: structuredClone(contact),
	})
}
</script>
