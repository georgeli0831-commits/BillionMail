<template>
	<n-card title="持久发现配置（Brave）" class="mb-16px">
		<n-flex align="center" class="mb-16px"
			><n-tag :type="status?.status === 'ready' ? 'success' : 'warning'">{{
				failed
					? '状态读取失败'
					: loading
						? '读取配置状态中'
						: status?.status === 'ready'
							? '配置就绪'
							: status?.status === 'storage_rights_required'
								? '待确认存储权利'
								: '未配置'
			}}</n-tag
			><n-button size="small" :loading="loading" @click="load">刷新状态</n-button></n-flex
		>
		<n-alert v-if="failed" type="warning" class="mb-16px"
			>无法确认服务状态，不会启动外部查询或展示模拟结果。</n-alert
		>
		<n-alert v-else type="info" class="mb-16px"
			>本卡仅显示原有 Brave 持久发现服务；其它引擎可在临时测试中选择。
			明确启动后才会消耗搜索额度。搜索摘要未经企业核实，不能证明客户类型或采购意向。AI
			网页研判在客户研究中另行启动。</n-alert
		>
		<n-descriptions v-if="status" :column="3" label-placement="top" bordered>
			<n-descriptions-item label="搜索开关">{{
				status.enabled ? '已启用' : '未启用'
			}}</n-descriptions-item>
			<n-descriptions-item label="API 配置">{{
				status.configured ? '已配置' : '未配置'
			}}</n-descriptions-item>
			<n-descriptions-item label="存储权利">{{
				status.storage_rights_confirmed ? '已确认' : '待业主确认'
			}}</n-descriptions-item>
		</n-descriptions>
		<ol>
			<li>
				使用正式搜索计划：由业主配置 Brave
				服务并确认结果持久存储权利。未配置或未确认时不得把外部结果存成客户资料；API
				密钥不会进入本页。请到<router-link to="/settings/search">搜索与获客 API 设置</router-link
				>配置；保存后点击刷新状态。
			</li>
			<li>
				手工提供公司与官网：在<router-link to="/outreach/companies">候选公司</router-link
				>中录入实际公司、官网及证据来源，后续研究按真实网址取证。不会生成或猜测邮箱。
			</li>
		</ol>
		<p class="text-secondary">
			研究与搜索按请求、页面、token 限额管理，不承诺未经确认的美元上限。<a
				href="https://api-dashboard.search.brave.com/app/documentation/general/terms-of-service"
				target="_blank"
				rel="noopener noreferrer"
				>Brave 官方条款</a
			>
		</p>
	</n-card>
</template>
<script setup lang="ts">
import { sourcingSearchProviderStatus } from '@/api/modules/sourcing-search'
import type { SearchProviderStatus } from '@/types/sourcing-search'
const emit = defineEmits<{ status: [value: SearchProviderStatus | null] }>()
const status = ref<SearchProviderStatus | null>(null),
	loading = ref(false),
	failed = ref(false)
let sequence = 0
async function load() {
	const current = ++sequence
	status.value = null
	emit('status', null)
	loading.value = true
	failed.value = false
	try {
		const data = await sourcingSearchProviderStatus()
		if (
			data.provider !== 'brave' ||
			typeof data.enabled !== 'boolean' ||
			typeof data.configured !== 'boolean' ||
			typeof data.storage_rights_confirmed !== 'boolean' ||
			!['not_configured', 'storage_rights_required', 'ready'].includes(data.status) ||
			(data.status === 'ready' &&
				!(data.enabled && data.configured && data.storage_rights_confirmed)) ||
			(data.status === 'storage_rights_required' &&
				!(data.enabled && data.configured && !data.storage_rights_confirmed))
		)
			throw new Error()
		if (current === sequence) {
			status.value = data
			emit('status', data)
		}
	} catch {
		if (current === sequence) {
			status.value = null
			failed.value = true
			emit('status', null)
		}
	} finally {
		if (current === sequence) loading.value = false
	}
}
onMounted(load)
onUnmounted(() => sequence++)
</script>
