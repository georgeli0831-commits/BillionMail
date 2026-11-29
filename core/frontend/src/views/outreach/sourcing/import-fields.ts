export const importFields = [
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
