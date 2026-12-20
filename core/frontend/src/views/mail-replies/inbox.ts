import { shallowRef, watch } from 'vue'
import { requestHealth } from '../overview/mail-health'

export interface InboxStatus {
	catching_up?: boolean
	unmatched_count?: number
	unread: number
	revision: string
	last_sync: number
	sync_error: boolean
	auto_sync: boolean
	ai_enabled: boolean
}

function status(value: InboxStatus) {
	if (
		!value ||
		(value.unmatched_count !== undefined &&
			(!Number.isSafeInteger(value.unmatched_count) || value.unmatched_count < 0)) ||
		!Number.isSafeInteger(value.unread) ||
		value.unread < 0 ||
		typeof value.revision !== 'string' ||
		!value.revision ||
		!Number.isSafeInteger(value.last_sync) ||
		value.last_sync < 0 ||
		!Number.isFinite(new Date(value.last_sync * 1000).getTime()) ||
		typeof value.sync_error !== 'boolean' ||
		typeof value.auto_sync !== 'boolean' ||
		typeof value.ai_enabled !== 'boolean'
	)
		throw new Error('Invalid inbox status')
	return value
}

// Only the sidebar owns the polling lifecycle. No messages or drafts are
// fetched outside the reply page, and no inbox state goes into localStorage.
export const inbox = shallowRef<InboxStatus>()
let currentToken = ''
let pending: AbortController | undefined
let marking = false

function clear() {
	pending?.abort()
	pending = undefined
	currentToken = ''
	marking = false
	inbox.value = undefined
}

export async function refreshInbox(read?: { thread_id: string; through_id: string }) {
	if (!currentToken || marking || (!read && (pending || document.hidden))) return false
	// A read must take precedence over a slower, older status response.
	pending?.abort()
	const task = new AbortController()
	pending = task
	marking = !!read
	const timer = window.setTimeout(() => task.abort(), 15000)
	try {
		const data = await requestHealth(
			'amanda_inbox',
			read ? { action: 'read', ...read } : { action: 'status' },
			currentToken,
			task.signal
		)
		if (pending !== task) return false
		task.signal.throwIfAborted()
		inbox.value = status(data)
		return true
	} catch {
		// Optional feature. Do not raise a login error or retain a stale badge.
		if (pending === task && !read) inbox.value = undefined
		return false
	} finally {
		window.clearTimeout(timer)
		if (pending === task) {
			pending = undefined
			marking = false
		}
	}
}

export function startInbox(token: () => string) {
	const poll = () => {
		void refreshInbox()
	}
	const stop = watch(
		token,
		value => {
			clear()
			currentToken = value
			poll()
		},
		{ immediate: true, flush: 'sync' }
	)
	const timer = window.setInterval(poll, 45000)
	document.addEventListener('visibilitychange', poll)
	window.addEventListener('focus', poll)
	return () => {
		stop()
		window.clearInterval(timer)
		document.removeEventListener('visibilitychange', poll)
		window.removeEventListener('focus', poll)
		clear()
	}
}
