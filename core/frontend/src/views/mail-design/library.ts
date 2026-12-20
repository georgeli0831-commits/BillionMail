import type { Block, Layout, Kind } from './design.ts'
import { imageBudget } from './design.ts'

export const photos = [
	{
		label: '甜点制作',
		text: 'Pastry preparation in a professional kitchen',
		src: 'https://okwhipwholesale.com/images/home/pastry-hero-1200.webp',
	},
	{
		label: '产品全家福',
		text: 'OK Whip culinary product range',
		src: 'https://okwhipwholesale.com/images/product-lineup-560.webp',
	},
	{
		label: '咖啡出品',
		text: 'Coffee service with whipped cream',
		src: 'https://okwhipwholesale.com/images/editorial/coffee-bar-cream-service-960.webp',
	},
	{
		label: '仓库实拍',
		text: 'Pallets prepared for distribution',
		src: 'https://okwhipwholesale.com/images/company/okwhip-warehouse-pallet-stock-960.webp',
	},
	{
		label: '慕斯甜点',
		text: 'Mousse dessert presentation',
		src: 'https://okwhipwholesale.com/images/applications/mousse-960.webp',
	},
]
export function photo(i: number): Block {
	const { src, text } = photos[i]
	return { kind: 'image', src, text }
}
const heading = (text: string): Block => ({ kind: 'heading', text })
const copy = (text: string): Block => ({ kind: 'text', text })
const button = (text: string, page: string): Block => ({
	kind: 'button',
	text,
	href: 'https://okwhipwholesale.com/' + page,
})
export const presets: (Layout & { name: string; cover: number })[] = [
	{
		name: '展会跟进',
		cover: 0,
		subject: 'Culinary supplies for {{company}}',
		body: 'Dear {{contact}},\n\nIt was good to meet you at the show. Which products would you like a closer look at? I can send a short selection for your team.\n\nBest regards,\nAmanda',
		design: {
			theme: 'forest',
			blocks: [
				photo(0),
				heading('A note from OK Whip'),
				{ kind: 'letter' },
				button('Explore the range', 'products'),
			],
		},
	},
	{
		name: '产品图册',
		cover: 1,
		subject: 'Which format fits {{company}}?',
		body: 'Dear {{contact}},\n\nWhat sort of kitchen or café do you supply? We can help you compare formats for your menu and equipment.\n\nBest regards,\nAmanda',
		design: {
			theme: 'navy',
			blocks: [
				heading('OK Whip  /  Culinary range'),
				photo(1),
				{ kind: 'letter' },
				{ kind: 'divider' },
				photo(2),
				copy('From the pastry counter to the coffee bar.'),
				button('View product details', 'products'),
			],
		},
	},
	{
		name: '询价与样品',
		cover: 4,
		subject: 'Next steps for {{company}}',
		body: 'Dear {{contact}},\n\nWhich product, quantity and destination should we use for your quotation? Let me know if you would like to discuss a sample as well.\n\nBest regards,\nAmanda',
		design: {
			theme: 'clay',
			blocks: [
				heading('Your sample request'),
				{ kind: 'letter' },
				photo(4),
				button('Share your requirements', 'quote'),
			],
		},
	},
	{
		name: '经销合作',
		cover: 3,
		subject: 'Wholesale options for {{company}}',
		body: 'Dear {{contact}},\n\nWhich sizes and pack quantities interest you? Please share your market and I’ll put together a list of suitable products.\n\nBest regards,\nAmanda',
		design: {
			theme: 'forest',
			blocks: [
				photo(3),
				heading('Wholesale enquiries'),
				{ kind: 'letter' },
				button('Wholesale information', 'wholesale'),
			],
		},
	},
]
export function newBlock(kind: Kind): Block {
	switch (kind) {
		case 'image':
			return photo(1)
		case 'video':
			return { kind, text: 'Watch the video', src: photos[2].src, href: '' }
		case 'gif':
			return { kind, text: 'Product demonstration', src: '' }
		case 'heading':
			return heading('OK Whip')
		case 'button':
			return button('View products', 'products')
		case 'text':
			return copy('')
		case 'whatsapp':
			return { kind, text: 'Chat on WhatsApp', href: '' }
		default:
			return { kind }
	}
}

// Only a re-encoded still or a size-limited GIF is retained. Never upload
// an original photo, a file name or a video to a third-party host.
export async function localPicture(file: File, budget: number, animated: boolean) {
	const isGIF = file.type === 'image/gif'
	if (animated && !isGIF) throw new Error('动图请选 GIF 文件，也可以直接粘贴动图网址。')
	if (budget < 1) throw new Error('随信图片已满，请更换较小的图片或用图片网址。')
	if (
		!['image/jpeg', 'image/png', 'image/webp', 'image/gif'].includes(file.type) ||
		file.size > 12 * 1024 * 1024
	)
		throw new Error('请选择 12 MB 以内的 JPG、PNG、WebP 或 GIF。视频请使用播放网址。')
	if (isGIF && file.size > budget) throw new Error('这张动图较大，请改用动图网址或更小的 GIF。')
	const url = URL.createObjectURL(file)
	try {
		const img = new Image()
		img.src = url
		try {
			await img.decode()
		} catch {
			throw new Error('图片打不开，请换一张。')
		}
		const w = img.naturalWidth,
			h = img.naturalHeight
		if (!w || !h || w * h > 36000000) throw new Error('图片像素过大，请选择较小的版本。')
		if (isGIF) {
			if (w > 1920 || h > 1920 || !/^GIF8[79]a/.test(await file.slice(0, 6).text()))
				throw new Error('请选择宽高都不超过 1920 的 GIF。')
			return await new Promise<string>((resolve, reject) => {
				const r = new FileReader()
				r.onload = () => resolve(String(r.result))
				r.onerror = () => reject(new Error('动图无法读取。'))
				r.readAsDataURL(file)
			})
		}
		const canvas = document.createElement('canvas')
		const ctx = canvas.getContext('2d')
		if (!ctx) throw new Error('请使用图片网址。')
		for (const cap of [1120, 900, 720, 560, 420]) {
			const scale = Math.min(1, cap / w, 1600 / h)
			canvas.width = Math.max(1, Math.round(w * scale))
			canvas.height = Math.max(1, Math.round(h * scale))
			ctx.fillStyle = '#fff'
			ctx.fillRect(0, 0, canvas.width, canvas.height)
			ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
			const bytes = canvas.toDataURL('image/jpeg', cap > 720 ? 0.82 : 0.72)
			if (
				bytes.startsWith('data:image/jpeg;') &&
				(bytes.length - 23) * 0.75 <= Math.min(budget, imageBudget * 0.58)
			)
				return bytes
		}
		throw new Error('随信图片总量有限，请改用图片网址，或先移除一张图片。')
	} finally {
		URL.revokeObjectURL(url)
	}
}
