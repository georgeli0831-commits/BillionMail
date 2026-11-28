import { createI18n } from 'vue-i18n'
import en from './lang/en.json'
import zh from './lang/zh.json'
import ja from './lang/ja.json'
import { initialLanguage, rememberLanguage, supportedLanguage } from './language'

const i18n = createI18n({
	legacy: false,
	globalInjection: true,
	locale: initialLanguage(),
	fallbackLocale: 'en',
	messages: {
		en,
		zh,
		ja,
	},
})

// 提供切换语言的方法
export const setLanguage = (locale: string) => {
	const language = supportedLanguage(locale) ? locale : initialLanguage()
	i18n.global.locale.value = language as typeof i18n.global.locale.value
	document.documentElement.lang = language === 'zh' ? 'zh-CN' : language
	rememberLanguage(language)
}

export default i18n

export { i18n }
