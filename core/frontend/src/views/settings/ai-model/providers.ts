export const providerPresets = [
	{
		label: 'DeepSeek',
		value: 'deepseek',
		baseUrl: 'https://api.deepseek.com/v1',
		documentation: 'https://api-docs.deepseek.com/api/create-chat-completion/',
	},
	{
		label: '千问 Qwen',
		value: 'qwen',
		baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
		documentation: 'https://help.aliyun.com/en/model-studio/base-url',
	},
	{
		label: 'OpenAI',
		value: 'openai',
		baseUrl: 'https://api.openai.com/v1',
		documentation: 'https://developers.openai.com/api/reference/resources/models/methods/list',
	},
	{
		label: 'Claude',
		value: 'claude',
		baseUrl: 'https://api.anthropic.com/v1',
		documentation: 'https://platform.claude.com/docs/en/api/messages/create',
	},
]
export const qwenRegions = [
	{ label: '中国内地', value: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
	{ label: '国际', value: 'https://dashscope-intl.aliyuncs.com/compatible-mode/v1' },
	{ label: '美国', value: 'https://dashscope-us.aliyuncs.com/compatible-mode/v1' },
]
// An empty edit means retain the server-side secret, never clear it.
export function keyUpdate(apiKey: string): { apiKey?: string } {
	return apiKey.trim() ? { apiKey: apiKey.trim() } : {}
}
