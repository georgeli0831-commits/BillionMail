<template>
	<div class="email-analytics-container">
		<div class="bt-title">{{ t('layout.menu.overview') }}</div>
		<mail-health />
		<!-- Top Filter Area -->
		<filter-bar
			v-model:domain="domain"
			v-model:date-range="dateRange"
			@update:domain="handleDataUpdate"
			@update:date-range="handleDataUpdate">
		</filter-bar>

		<!-- Main Metric Cards -->
		<div class="metrics-cards">
			<metric-card
				v-for="(item, key) in rateData"
				:key="key"
				:title="item.label"
				:value="item.value"
				:unit="item.unit">
			</metric-card>
			<metric-card
				class="cursor-pointer"
				:title="$t('overview.delayedQueue')"
				:value="delayedQueue"
				:text-color="delayedQueue > 0 ? theme.warningColor : ''"
				@click="onClickDelayedQueue">
			</metric-card>
		</div>

		<!-- Data Details Area -->
		<div class="detail-row">
			<!-- Left: Mail Provider Table -->
			<n-card class="provider-table-card" :title="$t('overview.mailProviders')">
				<provider-table v-model:value="providers" />
			</n-card>

			<!-- Right: Today's Sending Statistics -->
			<n-card class="send-today-card" :title="$t('overview.sendStats')">
				<send-today-stats :data="sendMail" @show-fail="handleShowFail" />
			</n-card>
		</div>

		<!-- Bottom Rate Charts Area -->
		<div class="rate-charts-card">
			<rate-chart-panel :bounce="bounceRate" :click="clickRate" :open="openRate" />
		</div>

		<fail-modal />
	</div>
</template>

<script lang="ts" setup>
import { useGlobalStore } from '@/store'
import { useDebounceFn } from '@vueuse/core'
import { useThemeVars } from 'naive-ui'
import { getDayTimeRange, isArray, isObject } from '@/utils'
import { useModal } from '@/hooks/modal/useModal'
import { getOverviewInfo } from '@/api/modules/overview'
import type { MailOverview, MailProvider, RateData } from './types'

import MailHealth from './components/MailHealth.vue'
import FilterBar from './components/FilterBar.vue'
import MetricCard from './components/MetricCard.vue'
import ProviderTable from './components/ProviderTable.vue'
import SendTodayStats from './components/SendTodayStats.vue'
import RateChartPanel from './components/RateChartPanel.vue'
import SendFailDetails from './components/SendFailDetails.vue'

const { t } = useI18n()

const theme = useThemeVars()

const domain = ref('')

const dateRange = ref(getDayTimeRange())

const providers = ref<MailProvider[]>([])

const rateData = reactive<RateData>({
	delivery_rate: { label: t('overview.delivered'), value: 0, unit: '%' },
	open_rate: { label: t('overview.opened'), value: 0, unit: '%' },
	click_rate: { label: t('overview.clicked'), value: 0, unit: '%' },
	bounce_rate: { label: t('overview.bounced'), value: 0, unit: '%' },
})

const delayedQueue = ref(0)

const sendMail = ref<MailOverview['send_mail_chart']>({
	column_type: 'hourly',
	dashboard: {
		delivered: 0,
		delivery_rate: 0,
		failed: 0,
		failure_rate: 0,
		sends: 0,
	},
	data: [],
})

const bounceRate = ref<MailOverview['bounce_rate_chart']>({
	column_type: 'hourly',
	data: [],
})

const clickRate = ref<MailOverview['click_rate_chart']>({
	column_type: 'hourly',
	data: [],
})

const openRate = ref<MailOverview['open_rate_chart']>({
	column_type: 'hourly',
	data: [],
})

const router = useRouter()

const onClickDelayedQueue = () => {
	router.push('/settings/send-queue')
}

const [FailModal, failModalApi] = useModal({
	component: SendFailDetails,
})

const handleShowFail = () => {
	failModalApi.setState({
		domain: domain.value,
		startTime: dateRange.value[0],
		endTime: dateRange.value[1],
	})
	failModalApi.open()
}

// Function to handle data update
const handleDataUpdate = useDebounceFn(fetchOverviewData, 300)

// Function to update rate data
const updateRateData = (dashboard: MailOverview['dashboard']) => {
	Object.entries(dashboard).forEach(([key, value]) => {
		if (key in rateData) {
			rateData[key].value = value
		}
	})
	delayedQueue.value = dashboard.delayed_queue
}

// Function to fetch overview data
async function fetchOverviewData() {
	const res = await getOverviewInfo({
		domain: domain.value,
		start_time: Math.floor(dateRange.value[0] / 1000),
		end_time: Math.floor(dateRange.value[1] / 1000),
	})

	if (isObject<MailOverview>(res)) {
		updateRateData(res.dashboard)

		providers.value = isArray(res.mail_providers) ? res.mail_providers : []
		sendMail.value = res.send_mail_chart
		bounceRate.value = res.bounce_rate_chart
		clickRate.value = res.click_rate_chart
		openRate.value = res.open_rate_chart
	}
}

// The shared console layout defaults to a desktop-width sidebar. Keep this
// adjustment local to the overview and leave an existing collapsed menu alone.
const layout = useGlobalStore()
const compact = window.matchMedia('(max-width: 800px)')
let autoCollapsed = false
function fitNavigation() {
	if (compact.matches && !layout.isCollapse) {
		layout.setCollapse()
		autoCollapsed = true
	} else if (!compact.matches) restoreNavigation()
}
function restoreNavigation() {
	if (autoCollapsed && layout.isCollapse) layout.setCollapse()
	autoCollapsed = false
}

onMounted(() => {
	fitNavigation()
	compact.addEventListener('change', fitNavigation)
	fetchOverviewData()
})
onUnmounted(() => {
	compact.removeEventListener('change', fitNavigation)
	restoreNavigation()
})
</script>

<style lang="scss" scoped>
:global(body:has(.email-analytics-container)) {
	min-width: 0;
}
.email-analytics-container {
	padding: 20px;
}

.metrics-cards {
	display: flex;
	justify-content: space-between;
	gap: 20px;
	margin-bottom: 20px;
}

.detail-row {
	display: flex;
	gap: 20px;
	margin-bottom: 20px;

	.provider-table-card,
	.send-today-card {
		flex: 1;
	}
}

.rate-charts-card {
	display: flex;
	gap: 20px;
}
@media (max-width: 1080px) {
	.metrics-cards {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(165px, 100%), 1fr));
	}
	.detail-row,
	.rate-charts-card {
		flex-direction: column;
	}
	:deep(.filter-bar),
	:deep(.date-filters) {
		flex-wrap: wrap;
		gap: 10px;
	}
	:deep(.filter-bar > *),
	:deep(.date-filters > *) {
		max-width: 100%;
	}
}

@media (max-width: 600px) {
	.email-analytics-container {
		padding: 12px;
	}
}
@media (max-width: 530px) {
	:global(body:has(.email-analytics-container) .n-layout-header) {
		padding-inline: 6px;
	}
	:global(body:has(.email-analytics-container) .header-left) {
		display: grid;
		grid-template-columns: 32px auto;
		gap: 2px;
	}
	:global(body:has(.email-analytics-container) .header-left > :first-child) {
		grid-row: span 2;
	}
	:global(body:has(.email-analytics-container) .header-right) {
		gap: 2px;
	}
	:global(body:has(.email-analytics-container) .n-layout-header .icon-btn) {
		width: 32px;
	}
}
</style>
