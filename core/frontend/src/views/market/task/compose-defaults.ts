import type { MailProviderSettings } from '@/api/modules/mail-provider'
import type { Template } from '@/views/market/template/interface'

export function senderChoices(settings: MailProviderSettings) {
	return (settings.sender_identities ?? [])
		.filter(identity => identity.reply_confirmed)
		.map(identity => ({
			label: `${identity.display_name} <${identity.email}>`,
			value: identity.email,
		}))
}

export function selectSender(
	options: { value: string }[],
	current: string | null,
	defaultEmail?: string
) {
	if (options.some(option => option.value === current)) return current
	return (
		options.find(option => option.value === defaultEmail)?.value ??
		(options.length === 1 ? options[0].value : null)
	)
}

export function templateSubject(template?: Pick<Template, 'subject' | 'temp_name'>) {
	const subject = template?.subject?.trim()
	const fallback = template?.temp_name.replace(/\s+/gu, ' ').trim() ?? ''
	return [...(subject || fallback)].slice(0, 200).join('').trim()
}
