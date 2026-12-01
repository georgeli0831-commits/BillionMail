// Vocabulary comparison follows the server; display spelling is preserved.
export const taxonomyKey = (value: string) =>
	value.normalize('NFKC').trim().replace(/\s+/gu, ' ').toLocaleLowerCase('und')
export const taxonomyValues = (value: string | string[] | null) => {
	const seen = new Set<string>()
	return (Array.isArray(value) ? value : value ? [value] : [])
		.map(item => item.normalize('NFKC').trim().replace(/\s+/gu, ' '))
		.filter(item => {
			const key = taxonomyKey(item)
			if (!key || seen.has(key)) return false
			seen.add(key)
			return true
		})
}
