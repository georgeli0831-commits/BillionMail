// Downstream Chinese console default; saved preferences remain authoritative.
export const DEFAULT_UI_LANGUAGE = 'zh'
const preferenceKey = 'billionmail-ui-language'
// Match the original server's language choices, including fallback-only packs.
const supported = ['zh', 'en', 'ja', 'de', 'tr'] as const
export type UiLanguage = (typeof supported)[number]

export function supportedLanguage(value: unknown): value is UiLanguage {
	return typeof value === 'string' && supported.includes(value as UiLanguage)
}

export function initialLanguage(): UiLanguage {
	try {
		const saved = localStorage.getItem(preferenceKey)
		return supportedLanguage(saved) ? saved : DEFAULT_UI_LANGUAGE
	} catch {
		return DEFAULT_UI_LANGUAGE
	}
}

export function rememberLanguage(language: UiLanguage): void {
	try {
		localStorage.setItem(preferenceKey, language)
	} catch {
		// Browser storage is optional; the server still owns the saved preference.
	}
}
