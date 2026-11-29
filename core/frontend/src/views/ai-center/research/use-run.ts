import type { SearchPage, SearchRun } from '@/types/sourcing-search'
import type { SourcingFilters, Strategy } from '@/types/sourcing'
import {
	startSourcingSearch,
	getSourcingSearch,
	sourcingSearchResults,
} from '@/api/modules/sourcing-search'
import { writeIntent, type Intent } from '@/views/outreach/sourcing/state'
import { RequestGate, searchSnapshot } from './state'

export function useSearchRun() {
	const result = ref<SearchPage | null>(null),
		busy = ref(false),
		error = ref(''),
		stopped = ref(false),
		history = ref<string[]>(['']),
		pageIndex = ref(0)
	const gate = new RequestGate()
	let intent: Intent | null = null
	async function start(strategy: Strategy, filters: SourcingFilters, limit: number) {
		if (busy.value) return
		const ticket = gate.begin()
		busy.value = true
		error.value = ''
		stopped.value = false
		try {
			const input = searchSnapshot(strategy, filters, limit)
			intent = writeIntent(intent, input)
			const page = await startSourcingSearch({ ...input, idempotency_key: intent.key })
			if (!gate.current(ticket)) return
			result.value = page
			history.value = ['']
			pageIndex.value = 0
			intent = null
		} catch {
			if (gate.current(ticket))
				error.value = '搜索未确认成功。请检查筛选字段或重试；相同内容重试会沿用操作编号。'
		} finally {
			if (gate.current(ticket)) busy.value = false
		}
	}
	async function readPage(
		run: SearchRun,
		cursor: string,
		ticket: number
	): Promise<SearchPage | null> {
		const page = await sourcingSearchResults({ run_id: run.id, cursor, limit: run.limit })
		return gate.current(ticket) ? page : null
	}
	async function navigate(direction: 'previous' | 'next') {
		if (busy.value || !result.value) return
		const run = result.value.run,
			oldIndex = pageIndex.value
		const cursor = direction === 'next' ? result.value.next_cursor : history.value[oldIndex - 1]
		if (direction === 'next' ? !cursor : oldIndex < 1) return
		const ticket = gate.begin()
		busy.value = true
		error.value = ''
		stopped.value = false
		try {
			const page = await readPage(run, cursor, ticket)
			if (!page) return
			result.value = page
			if (direction === 'next') {
				history.value = [...history.value.slice(0, oldIndex + 1), cursor]
				pageIndex.value = oldIndex + 1
			} else pageIndex.value = oldIndex - 1
		} catch {
			if (gate.current(ticket)) error.value = '结果页读取失败，请重试翻页。当前页资料保持不变。'
		} finally {
			if (gate.current(ticket)) busy.value = false
		}
	}
	async function loadExisting(runID: string) {
		if (busy.value || !runID.trim()) return
		const ticket = gate.begin()
		busy.value = true
		error.value = ''
		stopped.value = false
		try {
			const run = await getSourcingSearch(runID.trim())
			if (!gate.current(ticket)) return
			const page = await readPage(run, '', ticket)
			if (!page) return
			result.value = page
			history.value = ['']
			pageIndex.value = 0
			intent = null
		} catch {
			if (gate.current(ticket)) error.value = '搜索记录读取失败。请核对记录编号，或稍后重试。'
		} finally {
			if (gate.current(ticket)) busy.value = false
		}
	}
	function stopWaiting() {
		gate.stop()
		busy.value = false
		stopped.value = true
	}
	onUnmounted(() => gate.stop())
	return { result, busy, error, stopped, pageIndex, start, navigate, loadExisting, stopWaiting }
}
