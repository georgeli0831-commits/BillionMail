<template>
	<n-alert v-if="result.batch_name" type="info" class="mb-16px"
		>{{ result.batch_name }} · 临时结果未保存</n-alert
	>
	<div>
		<p role="status">
			{{ providerLabel(result.provider) }} · 临时结果 {{ result.results.length }} 条 · 请求
			{{ result.requests_used }} 次 · 已过滤 {{ result.excluded_results }} 条。
		</p>
		<n-alert v-if="result.unsupported_filters.length" type="warning" class="mb-12px"
			>提供方未执行的条件：{{
				result.unsupported_filters.map(filterLabel).join('、')
			}}。不能把这些条件当作已筛选。</n-alert
		>
		<p>
			联系方式均待人工核实；搜索片段、公开号码或提供方状态不证明 WhatsApp
			账号、邮箱有效性或联系许可。
		</p>
		<n-empty
			v-if="!result.results.length"
			description="本次没有可展示结果，可检查关键词、域名或地区。" />
		<n-list v-else bordered
			><n-list-item v-for="item in result.results" :key="item.url">
				<a
					v-if="safeURL(item.url)"
					:href="safeURL(item.url)"
					target="_blank"
					rel="noopener noreferrer"
					>{{ item.title || item.url }}</a
				>
				<strong v-else>{{ item.title || item.url }}</strong>
				<p>{{ item.description || '没有摘要' }}</p>
				<div v-for="(contact, index) in item.contacts || []" :key="index" class="mt-12px">
					<n-tag type="warning"
						>{{ contact.channel === 'email' ? '邮箱线索' : 'WhatsApp 线索' }} ·
						{{
							contact.status === 'provider_reported'
								? '提供方报告，未由本系统核验'
								: '搜索资料，未核验'
						}}</n-tag
					>
					<p class="break-all">{{ contact.value }}</p>
					<p v-if="contact.provider_status">
						提供方原始状态：{{ contact.provider_status }}（不代表本系统已验证或可联系）
					</p>
					<ul v-if="contact.sources.length">
						<li v-for="source in contact.sources" :key="source">
							<a
								v-if="safeURL(source)"
								:href="safeURL(source)"
								target="_blank"
								rel="noopener noreferrer"
								>来源：{{ source }}</a
							>
							<span v-else class="break-all">来源原值（仅文本）：{{ source }}</span>
						</li>
					</ul>
				</div>
			</n-list-item></n-list
		>
		<p>仅临时展示，无保存入口；离页清除，不自动创建客户、联系人或发送任务。</p>
	</div>
</template>
<script setup lang="ts">
import type { LocalSearchPreview } from '@/types/local-search'
import { providerLabel } from '@/views/settings/search/providers'
import { sourceReferenceURL } from '@/views/whatsapp/acquisition/filter-state'
const props = defineProps<{ result: LocalSearchPreview; protectWhatsAppLinks: boolean }>()
const filterLabels: Record<string, string> = {
	country: '国家 / 地区',
	search_lang: '搜索语言',
	contact_channel: '联系方式意图',
	contact_channel_verification: '联系方式可用性 / WhatsApp 账号核验（未执行）',
	query: '关键词（此服务仅按明确域名检索）',
	domain: '公司域名',
	count: '结果数量',
}
const filterLabel = (value: string) => filterLabels[value] || value
function safeURL(value: string) {
	try {
		const u = new URL(value)
		if (u.protocol !== 'https:' || u.username || u.password || (u.port && u.port !== '443'))
			return ''
		return props.protectWhatsAppLinks && !sourceReferenceURL(value) ? '' : u.href
	} catch {
		return ''
	}
}
</script>
