import type { ImportMappingField } from '@/types/sourcing'
export const importFields: { value: ImportMappingField; label: string; aliases: string[] }[] = [
	{
		value: 'name',
		label: '公司名称（必填）',
		aliases: [
			'company',
			'companyname',
			'consignee',
			'importer',
			'公司',
			'公司名称',
			'收货人',
			'收货公司',
		],
	},
	{ value: 'domain', label: '企业域名', aliases: ['domain', 'website', '网站', '域名'] },
	{ value: 'country', label: '国家 / 地区', aliases: ['country', '国家', '国家地区'] },
	{ value: 'state', label: '州 / 省', aliases: ['state', 'province', '州', '省'] },
	{
		value: 'entity_role',
		label: '身份（buyer/forwarder/broker/unknown）',
		aliases: ['entityrole', '企业身份'],
	},
	{ value: 'company_type', label: '客户类型代码', aliases: ['companytype', '客户类型'] },
	{
		value: 'company_type_label',
		label: '自定义企业类型（手动标签）',
		aliases: ['companytypelabel', 'customcompanytype', '自定义企业类型', '手动企业类型'],
	},
	{ value: 'industry', label: '行业', aliases: ['industry', '行业'] },
	{ value: 'size_band', label: '企业规模', aliases: ['sizeband', 'size', '规模'] },
	{
		value: 'products',
		label: '产品（逗号分隔）',
		aliases: ['products', 'product', '产品', '货物描述'],
	},
	{
		value: 'hs_codes',
		label: '已核实的 HS 编码（逗号分隔）',
		aliases: ['hscodes', 'hscode', 'hs编码'],
	},
	{
		value: 'shipment_date',
		label: '出货日期（YYYY-MM-DD）',
		aliases: ['shipmentdate', 'date', '出货日期'],
	},
	{ value: 'shipment_count', label: '出货次数', aliases: ['shipmentcount', '出货次数'] },
	{ value: 'notes', label: '备注', aliases: ['notes', '备注'] },
	{ value: 'email', label: '邮箱（导入后一律未验证）', aliases: ['email', '邮箱', '电子邮箱'] },
	{
		value: 'email_source_url',
		label: '邮箱来源网址',
		aliases: ['emailsourceurl', '邮箱来源', '邮箱来源网址'],
	},
	{ value: 'contact_name', label: '联系人姓名', aliases: ['contactname', '联系人', '联系人姓名'] },
	{
		value: 'phone',
		label: '普通电话原值（不推断国家码或 WhatsApp 账号）',
		aliases: [
			'phone',
			'telephone',
			'tel',
			'phonenumber',
			'mobile',
			'电话',
			'电话号',
			'电话号码',
			'联系电话',
			'手机',
			'手机号',
			'手机号码',
			'国际电话',
		],
	},
	{
		value: 'phone_source_url',
		label: '电话来源网址（文件声明，未抓取）',
		aliases: [
			'phonesourceurl',
			'telephonesourceurl',
			'电话来源',
			'电话来源网址',
			'电话来源链接',
			'电话号码来源',
		],
	},
	{
		value: 'whatsapp_url',
		label: 'WhatsApp 链接原值（未平台核验）',
		aliases: [
			'whatsappurl',
			'whatsapplink',
			'whatsapp',
			'waurl',
			'walink',
			'whatsapp链接',
			'whatsapp网址',
		],
	},
	{
		value: 'whatsapp_source_url',
		label: 'WhatsApp 来源网址（文件声明，未抓取）',
		aliases: [
			'whatsappsourceurl',
			'whatsapplinksourceurl',
			'whatsapp来源',
			'whatsapp来源网址',
			'whatsapp链接来源',
			'whatsapp链接来源网址',
		],
	},
]
export function suggestMapping(columns: string[]): Record<string, number | null> {
	const normalized = columns.map(item => item.toLowerCase().replace(/[\s_\-/.]/g, ''))
	return Object.fromEntries(
		importFields.map(field => {
			const index = normalized.findIndex(item => field.aliases.includes(item))
			return [field.value, index < 0 ? null : index]
		})
	)
}
