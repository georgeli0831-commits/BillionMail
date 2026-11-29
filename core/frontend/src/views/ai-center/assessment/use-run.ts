import {
	startSourcingAI,
	getSourcingAI,
	resultSourcingAI,
	cancelSourcingAI,
} from '@/api/modules/sourcing-ai'
import { AssessmentSession, type SessionState } from './session'
export function useAssessmentRun() {
	const state = shallowRef<SessionState>({
		run: null,
		result: null,
		busy: false,
		polling: false,
		error: '',
	})
	const session = new AssessmentSession(
		{
			start: startSourcingAI,
			get: getSourcingAI,
			result: resultSourcingAI,
			cancel: cancelSourcingAI,
		},
		next => {
			state.value = next
		}
	)
	onUnmounted(() => session.dispose())
	return {
		state,
		start: session.start.bind(session),
		load: session.load.bind(session),
		cancel: session.cancel.bind(session),
	}
}
