import test from 'node:test'
import assert from 'node:assert/strict'
import { parseLocalFile, declaredFileHash } from '../src/views/outreach/sourcing/parser-client.ts'

async function fakeEnvironment(mode, run) {
	const oldWorker = globalThis.Worker,
		oldWindow = globalThis.window
	const instances = [],
		delays = []
	globalThis.Worker = class {
		constructor(url, options) {
			this.url = url
			this.options = options
			instances.push(this)
		}
		postMessage(task) {
			this.task = task
			if (mode === 'ok')
				queueMicrotask(() =>
					this.onmessage({ data: { id: task.id, ok: true, result: ['Synthetic'] } })
				)
			if (mode === 'error') queueMicrotask(() => this.onerror())
		}
		terminate() {
			this.terminated = true
		}
	}
	globalThis.window = {
		setTimeout(callback, delay) {
			delays.push(delay)
			if (mode === 'timeout') queueMicrotask(callback)
			return 1
		},
		clearTimeout() {},
	}
	try {
		await run(instances, delays)
	} finally {
		globalThis.Worker = oldWorker
		globalThis.window = oldWindow
	}
}
test('worker is module-local, receives transferable buffer and is terminated after result', async () => {
	await fakeEnvironment('ok', async (instances, delays) => {
		assert.deepEqual(await parseLocalFile(new File(['name\nSynthetic'], 'synthetic.csv')), [
			'Synthetic',
		])
		assert.equal(instances[0].options.type, 'module')
		assert.equal(instances[0].task.filename, 'synthetic.csv')
		assert.equal(instances[0].terminated, true)
		assert.deepEqual(delays, [10000])
	})
})
test('worker timeout and runtime error terminate parsing with bounded messages', async () => {
	await fakeEnvironment('timeout', async instances => {
		await assert.rejects(parseLocalFile(new File(['name\nSynthetic'], 'sample.csv')), /10 秒/)
		assert.equal(instances[0].terminated, true)
	})
	await fakeEnvironment('error', async instances => {
		await assert.rejects(
			parseLocalFile(new File(['name\nSynthetic'], 'sample.csv')),
			/文件解析失败/
		)
		assert.equal(instances[0].terminated, true)
	})
})
test('oversize file is refused before reading or hashing bytes', async () => {
	let reads = 0
	const file = {
		size: 5 * 1024 * 1024 + 1,
		arrayBuffer() {
			reads++
			throw new Error('must not read')
		},
	}
	await assert.rejects(parseLocalFile(file), /5 MiB/)
	await assert.rejects(declaredFileHash(file), /5 MiB/)
	assert.equal(reads, 0)
})
