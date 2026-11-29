<template>
	<n-alert type="info" class="mb-12px"
		>下面是有引用的联系方式快照。文件内容为导入声明，公开性未核实；未平台核验，WhatsApp
		许可未知。普通电话不等于 WhatsApp 账号。</n-alert
	>
	<n-alert v-if="result.truncated" type="warning" class="mb-12px"
		>联系方式证据达到读取上限，未展示部分不代表不存在。请查看公司当前资料。</n-alert
	>
	<n-empty
		v-if="!result.contacts.length"
		size="small"
		description="暂无可确认格式且有引用的联系方式；不猜测号码或账号" />
	<n-card v-for="(contact, index) in result.contacts" :key="index" size="small" class="mb-12px">
		<n-space
			><n-tag>{{
				contact.kind === 'whatsapp_url' ? '有引用的 WhatsApp 链接' : '普通国际电话'
			}}</n-tag
			><n-tag type="warning">未平台核验 · 许可未知</n-tag></n-space
		>
		<p class="break-all">{{ contact.canonical }}</p>
		<n-flex
			><n-button :disabled="busy" @click="copy(contact.canonical)">复制原值</n-button
			><n-button
				v-if="contact.kind === 'phone' || officialWhatsAppURL(contact.whatsapp_url)"
				:disabled="busy"
				@click="emit('prepare', contact)"
				>{{ contact.kind === 'phone' ? '登记待核实电话资料' : '准备转入沟通工作台' }}</n-button
			></n-flex
		>
		<p v-if="contact.kind === 'phone'" class="text-secondary">
			仅保留为普通电话资料，不据此生成 WhatsApp 用户身份或 BSUID。
		</p>
		<n-collapse
			><n-collapse-item :title="`查看 ${contact.provenance.length} 项原值与来源`" name="sources"
				><provenance-record
					v-for="(source, sourceIndex) in contact.provenance"
					:key="sourceIndex"
					:source="source" /></n-collapse-item
		></n-collapse>
	</n-card>
	<p v-if="copyResult" role="status">{{ copyResult }}</p>
	<n-collapse v-if="result.unknown.length"
		><n-collapse-item :title="`待核实联系方式：${result.unknown.length} 项`" name="unknown">
			<n-card v-for="(item, index) in result.unknown" :key="index" size="small" class="mb-12px"
				><n-tag type="warning">不能用作已找到的联系方式</n-tag>
				<p>{{ unknownReason(item.reason) }}</p>
				<provenance-record :source="item.provenance"
			/></n-card> </n-collapse-item
	></n-collapse>
</template>
<script setup lang="ts">
import type { PublicChannelResult, PublicChannelContact } from '@/types/whatsapp-acquisition'
import { officialWhatsAppURL } from './filter-state'
import ProvenanceRecord from './ProvenanceRecord.vue'
const props = withDefaults(defineProps<{ result: PublicChannelResult; busy?: boolean }>(), {
	busy: false,
})
const emit = defineEmits<{ prepare: [contact: PublicChannelContact] }>()
const copyResult = ref('')
watch(
	() => props.result,
	() => {
		copyResult.value = ''
	}
)
async function copy(value: string) {
	try {
		await navigator.clipboard.writeText(value)
		copyResult.value = '已复制原值。复制或查看资料不代表取得营销同意。'
	} catch {
		copyResult.value = '复制失败，可手动选择上面的纯文本复制。'
	}
}
const unknownReason = (reason: string) =>
	(
		({
			missing_source: '缺少可核对来源，保留待核实。',
			invalid_phone: '号码格式无法确认，不自动补国家码。',
			invalid_whatsapp_url: '不能确认为公开的官方 WhatsApp 链接。',
		}) as Record<string, string>
	)[reason] || '记录格式或来源仍需核对，未计作可用联系方式。'
</script>
