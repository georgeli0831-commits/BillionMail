import { defineStore } from 'pinia'
import { isObject } from '@/utils'
import { getLanguages, setLanguage as setLanguageApi } from '@/api/modules/public'
import { initialLanguage, rememberLanguage, supportedLanguage } from '@/i18n/language'

interface LangResponse {
	current_language: string
	available_languages: Array<{ cn: string; name: string }>
}

export default defineStore('GlobalStore', () => {
	const domainSource = ref("")
	const lang = ref(initialLanguage())

	const langList = ref<Array<{ cn: string; name: string }>>([])

	const isCollapse = ref(false)

	const temp_subject = ref("")

	const setCollapse = () => {
		isCollapse.value = !isCollapse.value
	}

	const getLang = async () => {
		if (langList.value.length > 0) return

		const res = await getLanguages()
		if (isObject<LangResponse>(res)) {
			if (supportedLanguage(res.current_language)) {
				lang.value = res.current_language
				rememberLanguage(lang.value)
			}
			if (Array.isArray(res.available_languages)) {
				langList.value = res.available_languages.filter(item =>
					item && typeof item.name === 'string' && typeof item.cn === 'string'
				)
			}
		}
	}

	const setLang = async (language: string) => {
		await setLanguageApi({ language })
		if (supportedLanguage(language)) {
			lang.value = language
			rememberLanguage(language)
		}
	}

	return {
		domainSource,
		lang,
		langList,
		isCollapse,
		temp_subject,
		getLang,
		setLang,
		setCollapse,
	}
}, {
	persist: [
		{
			pick: ["domainSource"],
			storage: localStorage
		}
	]
})
