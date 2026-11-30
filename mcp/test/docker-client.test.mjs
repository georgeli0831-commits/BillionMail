import assert from 'node:assert/strict';
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { DockerCoreClient } from '../dist/docker-client.js';
import { dockerProfile, INSPECT_FORMAT, validateContainer } from '../dist/docker-profile.js';
import { TOKEN_A, TOOL } from './fixtures.mjs';

const PROFILE = { version: 1, docker_host: 'unix:///private/tmp/synthetic-docker.sock', project: 'synthetic-project', core_id: 'a'.repeat(64), core_name: 'synthetic-core', core_image: 'sha256:' + 'c'.repeat(64), guard_id: 'b'.repeat(64), guard_name: 'synthetic-guard', guard_image: 'sha256:' + 'd'.repeat(64), net_namespace: 'net:[4026531234]' };
function fixture(t) {
  const directory = mkdtempSync(path.join(realpathSync(tmpdir()), 'mcp-docker-fixture-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const file = path.join(directory, 'profile.json');
  writeFileSync(file, JSON.stringify(PROFILE), { mode: 0o600 });
  return file;
}
const inspect = service => ({ id: PROFILE[service + '_id'], name: '/' + PROFILE[service + '_name'], image: PROFILE[service + '_image'], running: true, paused: false, project: PROFILE.project, service, network_mode: service === 'core' ? 'container:' + PROFILE.guard_id : 'synthetic-internal', privileged: false, cap_add: service === 'core' ? ['NET_BIND_SERVICE'] : ['NET_ADMIN'], cap_drop: ['ALL'], ports: {}, mount_sources: ['/private/tmp/synthetic-conf'], mount_destinations: ['/synthetic-conf'] });
test('production core NET_BIND_SERVICE metadata is accepted only with its exact capability boundary', () => {
  const core = { ...inspect('core'), cap_add: ['NET_BIND_SERVICE'] };
  assert.doesNotThrow(() => validateContainer(core, PROFILE, 'core'));
  assert.doesNotThrow(() => validateContainer({ ...core, cap_add: ['CAP_NET_BIND_SERVICE'] }, PROFILE, 'core'));
  for (const cap_add of [null, [], ['NET_RAW'], ['NET_ADMIN'], ['CAP_NET_RAW'], ['CAP_NET_ADMIN'], ['cap_net_bind_service'], ['CAP_CAP_NET_BIND_SERVICE'], ['NET_BIND_SERVICE', 'NET_RAW'], ['NET_BIND_SERVICE', 'NET_ADMIN'], ['NET_BIND_SERVICE', 'NET_BIND_SERVICE'], ['CAP_NET_BIND_SERVICE', 'NET_RAW'], ['CAP_NET_BIND_SERVICE', 'NET_BIND_SERVICE']])
    assert.throws(() => validateContainer({ ...core, cap_add }, PROFILE, 'core'));
  assert.throws(() => validateContainer({ ...core, cap_drop: [] }, PROFILE, 'core'));
  assert.throws(() => validateContainer({ ...core, cap_drop: ['ALL', 'NET_RAW'] }, PROFILE, 'core'));
});
function runner(records, patch = {}) {
  return async (profile, args, input, signal, limit) => {
    records.push({ profile, args, input, limit });
    if (signal.aborted) throw Error('cancelled');
    if (args[0] === 'inspect') return Buffer.from([inspect('core'), inspect('guard')].map(row => JSON.stringify({ ...row, ...(patch[row.service] || {}) })).join('\n'));
    if (args.includes('readlink')) return Buffer.from((patch.namespace || PROFILE.net_namespace) + '\n');
    return Buffer.from(JSON.stringify(patch.body || { result: { ephemeral: true, marker: '{{unchanged}}' } }) + '\n' + (patch.status || '200'));
  };
}

test('reviewed bridge forwards only fixed inspect/readlink/curl argv; authorization is stdin only', async t => {
  const records = [], client = new DockerCoreClient(fixture(t), runner(records));
  const value = await client.call(`Bearer ${TOKEN_A}`, 'sourcing_search_preview', { query: 'quote"\nurl = "https://evil.invalid"', confirm: true });
  assert.equal(value.ephemeral, true);
  assert.equal(records.length, 4);
  assert.deepEqual(records[0].args, ['inspect', '--type', 'container', '--format', INSPECT_FORMAT, PROFILE.core_id, PROFILE.guard_id]);
  assert.deepEqual(records[3].args, ['exec', '-i', PROFILE.core_id, '/usr/bin/curl', '--disable', '--config', '-']);
  assert.ok(records[3].input.includes(`Authorization: Bearer ${TOKEN_A}`));
  assert.ok(records.every(row => !JSON.stringify(row.args).includes(TOKEN_A)));
  assert.equal(records[3].input.split('\n').filter(line => line.startsWith('url =')).length, 1);
  assert.ok(records[3].input.includes('http://127.0.0.1:18951/api/okwhip/agent/v1/call'));
  assert.ok(!INSPECT_FORMAT.includes('.Config.Env'));
});

test('invalid profile endpoints, injected fields and mutable targets are refused', () => {
  for (const patch of [{ docker_host: 'tcp://127.0.0.1:2375' }, { docker_host: 'unix:///tmp/../socket' }, { project: 'x;sh' }, { core_id: 'name-is-not-id' }, { net_namespace: 'host' }, { command: '/bin/sh' }, { core_id: PROFILE.guard_id }]) assert.throws(() => dockerProfile({ ...PROFILE, ...patch }));
});

test('wrong project/name/image/namespace/caps/socket mount refuse before HTTP request', async t => {
  for (const patch of [{ core: { project: 'foreign' } }, { core: { name: '/foreign' } }, { core: { image: 'sha256:' + 'e'.repeat(64) } }, { core: { cap_add: ['NET_RAW'] } }, { core: { cap_drop: [] } }, { core: { ports: { '18951/tcp': [{ HostPort: '18951' }] } } }, { core: { mount_sources: ['/private/tmp/synthetic-docker.sock'] } }, { core: { mount_destinations: ['/var/run/docker.sock'] } }, { core: { network_mode: 'host' } }, { guard: { running: false } }, { namespace: 'net:[4026539999]' }]) {
    const records = [], client = new DockerCoreClient(fixture(t), runner(records, patch));
    await assert.rejects(client.call(`Bearer ${TOKEN_A}`, 'x', {}));
    assert.ok(!records.some(row => row.args.includes('/usr/bin/curl')));
  }
});

test('backend errors and redirects expose only safe codes, without following or raw body disclosure', async t => {
  for (const status of ['307', '429']) {
    const records = [], client = new DockerCoreClient(fixture(t), runner(records, { status, body: { error: { code: 'RATE_LIMITED', message: 'synthetic-private-cause' } } }));
    await assert.rejects(client.call(`Bearer ${TOKEN_A}`, 'x', {}), error => error.code === 'RATE_LIMITED' && !String(error).includes('synthetic-private-cause'));
    assert.equal(records.filter(row => row.args.includes('/usr/bin/curl')).length, 1);
  }
});

test('catalog preserves Go-owned tool metadata with no local business schema', async t => {
  const client = new DockerCoreClient(fixture(t), runner([], { body: { tools: [TOOL] } }));
  assert.deepEqual((await client.catalog(`Bearer ${TOKEN_A}`)).tools, [TOOL]);
});

test('one shared bridge deadline and caller cancellation bound a stalled inspect without HTTP', async t => {
  const stall = async (_profile, _args, _input, signal) => new Promise((_resolve, reject) => { signal.addEventListener('abort', () => reject(Error('synthetic-private-cause')), { once: true }); });
  const client = new DockerCoreClient(fixture(t), stall, 30);
  const before = Date.now();
  await assert.rejects(client.catalog(`Bearer ${TOKEN_A}`));
  assert.ok(Date.now() - before < 500);
  const abort = new AbortController(), normal = new DockerCoreClient(fixture(t), stall);
  const pending = normal.catalog(`Bearer ${TOKEN_A}`, abort.signal);
  abort.abort();
  await assert.rejects(pending);
});
