import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { chmodSync, linkSync, mkdtempSync, realpathSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { PassThrough } from 'node:stream';
import test from 'node:test';
import { SSHCoreClient, createSSHRunner, sshArgs, SSH_ARGUMENT_LIMIT, SSH_REQUEST_LIMIT, SSH_RESPONSE_LIMIT } from '../dist/ssh-client.js';
import { parseSSHJSON, readSSHProfile, sshProfile, validateSSHFiles } from '../dist/ssh-profile.js';
import { TOOL } from './fixtures.mjs';

const AUTH = 'Bearer bmcp_' + 'A'.repeat(43);
const response = (body, status = 200) => Buffer.from(JSON.stringify({ version: 1, status, body }));
function fixture(t) {
  const directory = mkdtempSync(path.join(realpathSync(tmpdir()), 'mcp-ssh-fixture-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const identity = path.join(directory, 'synthetic-private-key');
  const known = path.join(directory, 'synthetic-known-hosts');
  const file = path.join(directory, 'profile.json');
  writeFileSync(identity, 'Synthetic metadata fixture; not an SSH private key', { mode: 0o600 });
  writeFileSync(known, 'Synthetic host identity fixture; not used by SSH', { mode: 0o600 });
  const profile = { version: 1, host: '192.0.2.10', port: 22, user: 'okwhip-mcp', client_id: 'codex-remote', identity_file: identity, known_hosts_file: known };
  writeFileSync(file, JSON.stringify(profile), { mode: 0o600 });
  return { directory, identity, known, file, profile };
}

test('SSH profile accepts only explicit targets, restricted account/client and canonical private paths', t => {
  const { profile, file } = fixture(t);
  assert.deepEqual(readSSHProfile(file), profile);
  assert.ok(Object.isFrozen(sshProfile(profile)));
  assert.doesNotThrow(() => sshProfile({ ...profile, host: 'mcp.example.com', client_id: 'claude-remote' }));
  for (const client_id of ['codex-drafts', 'claude-drafts', 'codex-audit', 'claude-audit', 'codex-acquire', 'claude-acquire', 'codex-import', 'claude-import']) {
    const draft = sshProfile({ ...profile, client_id });
    assert.equal(draft.client_id, client_id);
    assert.deepEqual(sshArgs(draft), sshArgs(profile));
  }
  for (const patch of [{ version: 2 }, { host: '-oProxyCommand=evil' }, { host: '192.168.001.2' }, { host: '::1' }, { host: 'host name.example' }, { host: 'x;sh.example' }, { host: 'example.com.' }, { host: 'localhost' }, { port: 0 }, { port: 65536 }, { port: '22' }, { user: 'root' }, { client_id: 'codex-desktop' }, { identity_file: '/a/../key' }, { identity_file: '/a/%h' }, { identity_file: '/a/a b' }, { known_hosts_file: profile.identity_file }, { command: '/bin/sh' }, { headers: {} }, { docker_host: 'unix:///socket' }]) {
    assert.throws(() => sshProfile({ ...profile, ...patch }), /refused/);
  }
});

test('outer duplicate keys are rejected even when escaped, without confusing nested business keys', () => {
  for (const raw of ['{"version":1,"version":1}', '{"version":1,"\\u0076ersion":1}', '{"body":{},"status":200,"status":200}']) assert.throws(() => parseSSHJSON(raw));
  const raw = '{"version":1,"status":200,"body":{"version":2,"nested":[{"status":5}],"text":"\\\"body\\\":{}"}}';
  assert.deepEqual(parseSSHJSON(raw), JSON.parse(raw));
});

test('profile and SSH files reject broad modes, hardlinks, symlinks and wrong owners without key reads', t => {
  const { directory, file, profile, identity } = fixture(t);
  chmodSync(file, 0o644); assert.throws(() => readSSHProfile(file)); chmodSync(file, 0o600);
  chmodSync(identity, 0o400); assert.throws(() => validateSSHFiles(profile)); chmodSync(identity, 0o600);
  const hard = path.join(directory, 'hard'); linkSync(identity, hard);
  assert.throws(() => validateSSHFiles(profile)); rmSync(hard);
  const alias = path.join(directory, 'alias'); symlinkSync(identity, alias);
  assert.throws(() => validateSSHFiles({ ...profile, identity_file: alias }));
  const parent = path.join(directory, 'parent'); symlinkSync(directory, parent);
  assert.throws(() => validateSSHFiles({ ...profile, identity_file: path.join(parent, 'synthetic-private-key') }));
  const original = process.getuid;
  try { process.getuid = () => original() + 1; assert.throws(() => validateSSHFiles(profile)); }
  finally { process.getuid = original; }
});

test('SSH argv is fixed, host-verified, noninteractive, without forwarding or credential values', t => {
  const { profile } = fixture(t), args = sshArgs(profile);
  assert.deepEqual(args.slice(-3), ['--', '192.0.2.10', 'okwhip-mcp-v1']);
  for (const setting of ['BatchMode=yes', 'IdentitiesOnly=yes', 'IdentityAgent=none', 'StrictHostKeyChecking=yes', 'GlobalKnownHostsFile=/dev/null', 'UpdateHostKeys=no', 'PasswordAuthentication=no', 'KbdInteractiveAuthentication=no', 'ProxyCommand=none', 'ProxyJump=none', 'ClearAllForwardings=yes', 'ForwardAgent=no', 'PermitLocalCommand=no', 'ControlMaster=no', 'ControlPath=none', 'ControlPersist=no', 'ConnectionAttempts=1']) assert.ok(args.includes(setting));
  assert.ok(args.includes(profile.identity_file));
  assert.ok(args.includes('UserKnownHostsFile=' + profile.known_hosts_file));
  assert.ok(!JSON.stringify(args).includes(AUTH));
});

test('catalog and calls use one exact envelope and preserve Go-owned schemas/results', async t => {
  const { file } = fixture(t), records = [];
  const client = new SSHCoreClient(file, async (_profile, input, _signal, limit) => {
    const envelope = JSON.parse(input); records.push({ envelope, input, limit });
    return envelope.operation === 'catalog' ? response({ tools: [TOOL] }) : response({ result: { echo: envelope.arguments } });
  });
  assert.deepEqual((await client.catalog(AUTH)).tools, [TOOL]);
  assert.deepEqual(records[0].envelope, { version: 1, operation: 'catalog', authorization: AUTH });
  const args = { nested: { text: '"\nurl = https://evil.invalid {{Keep}}' } };
  assert.deepEqual(await client.call(AUTH, 'sourcing_companies_list', args), { echo: args });
  assert.deepEqual(records[1].envelope, { version: 1, operation: 'call', authorization: AUTH, tool: 'sourcing_companies_list', arguments: args });
  assert.ok(records.every(record => record.limit === SSH_RESPONSE_LIMIT && Buffer.byteLength(record.input) <= SSH_REQUEST_LIMIT));
  assert.equal(records.length, 2);
});

test('invalid bearer, tool, argument shape and exact 64KiB limit refuse before runner', async t => {
  const { file } = fixture(t); let calls = 0;
  const client = new SSHCoreClient(file, async () => { calls++; return response({ result: {} }); });
  for (const auth of ['', 'Bearer legacy-token', AUTH + '=', AUTH + '\n', 'Bearer bmcp_' + 'A'.repeat(42), 'Bearer bmcp_' + 'A'.repeat(44)]) {
    await assert.rejects(client.catalog(auth), error => error.code === 'UNAUTHORIZED');
  }
  for (const tool of ['Uppercase', 'x;sh', 'x'.repeat(65), '']) await assert.rejects(client.call(AUTH, tool, {}), error => error.code === 'INVALID_ARGUMENT');
  const circular = {}; circular.self = circular;
  for (const args of [null, [], 'string', circular, { value: 1n }, { toJSON: () => 'wrong-shape' }]) await assert.rejects(client.call(AUTH, 'x', args), error => error.code === 'INVALID_ARGUMENT');
  assert.equal(calls, 0);
  const exact = { text: 'x'.repeat(SSH_ARGUMENT_LIMIT - Buffer.byteLength(JSON.stringify({ text: '' }))) };
  await client.call(AUTH, 'x', exact); assert.equal(calls, 1);
  await assert.rejects(client.call(AUTH, 'x', { text: exact.text + 'x' }), error => error.code === 'INVALID_ARGUMENT');
  assert.equal(calls, 1);
});

test('malformed, oversized, invalid UTF8 and unexpected response envelopes fail closed', async t => {
  const { file } = fixture(t);
  const invalid = [Buffer.from('not json'), Buffer.from('{"version":1}'), Buffer.from(JSON.stringify({ version: 1, status: 200, body: { tools: [TOOL] }, extra: true })),
    Buffer.from(JSON.stringify({ version: 2, status: 200, body: { tools: [TOOL] } })), Buffer.from(JSON.stringify({ version: 1, status: '200', body: {} })),
    response({ wrong: true }), Buffer.from('{"version":1,"status":500,"status":200,"body":{"tools":[]}}'), Buffer.alloc(SSH_RESPONSE_LIMIT + 1), Buffer.from([0xff])];
  for (const output of invalid) await assert.rejects(new SSHCoreClient(file, async () => output).catalog(AUTH));
  await assert.rejects(new SSHCoreClient(file, async () => response({ result: {}, secret: 'do-not-return' })).call(AUTH, 'x', {}));
});

test('legal multi-megabyte evidence with quoted braces survives the outer-envelope check', async t => {
  const { file } = fixture(t), evidence = '证据 {"status":200,"version":2} \\ '.repeat(40000);
  const output = response({ result: { evidence, nested: [{ status: 2, body: { version: 3 } }] } });
  assert.ok(output.length > 1024 * 1024 && output.length < SSH_RESPONSE_LIMIT);
  const result = await new SSHCoreClient(file, async () => output).call(AUTH, 'sourcing_companies_get', {});
  assert.equal(result.evidence, evidence); assert.equal(result.nested[0].body.version, 3);
});

test('HTTP refusals and SSH failures reveal only safe errors and never retry', async t => {
  const { file } = fixture(t);
  for (const [status, body, expected] of [[403, { error: { code: 'FORBIDDEN', message: 'synthetic-private-cause' } }, 'FORBIDDEN'], [302, {}, 'UNAVAILABLE'], [401, { error: { code: 'UNAUTHORIZED' } }, 'UNAUTHORIZED'], [500, { error: { code: 'unsafe-cause' } }, 'UNAVAILABLE']]) {
    let count = 0;
    const client = new SSHCoreClient(file, async () => { count++; return response(body, status); });
    await assert.rejects(client.catalog(AUTH), error => error.code === expected && !String(error).includes('synthetic-private-cause'));
    assert.equal(count, 1);
  }
  await assert.rejects(new SSHCoreClient(file, async () => { throw Error('synthetic-secret'); }).catalog(AUTH), error => error.code === 'UNAVAILABLE' && !String(error).includes('synthetic-secret'));
});

test('single shared deadline and cancellation stop a stalled SSH request', async t => {
  const { file } = fixture(t);
  const stall = async (_profile, _input, signal) => new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(Error('private failure')), { once: true }));
  const before = Date.now(), timed = new SSHCoreClient(file, stall, 25);
  await assert.rejects(timed.catalog(AUTH)); assert.ok(Date.now() - before < 500);
  const controller = new AbortController(), client = new SSHCoreClient(file, stall);
  const pending = client.call(AUTH, 'x', {}, controller.signal); controller.abort(); await assert.rejects(pending);
  const aborted = new AbortController(); aborted.abort(); let calls = 0;
  await assert.rejects(new SSHCoreClient(file, async () => { calls++; return response({}); }).catalog(AUTH, aborted.signal));
  assert.equal(calls, 0);
  for (const timeout of [0, 8001, 1.5]) assert.throws(() => new SSHCoreClient(file, stall, timeout));
});

function fakeSpawn(options = {}) {
  const records = [];
  const spawn = (executable, args, config) => {
    const child = Object.assign(new EventEmitter(), { stdin: new PassThrough(), stdout: new PassThrough(), stderr: new PassThrough() });
    const record = { executable, args, config, input: '', kills: [] }; records.push(record);
    child.stdin.on('data', chunk => { record.input += chunk.toString(); });
    child.kill = signal => { record.kills.push(signal); queueMicrotask(() => child.emit('close', null)); return true; };
    queueMicrotask(() => {
      if (options.stall) return;
      if (options.pipeError) { child[options.pipeError].emit('error', Error('synthetic-private-IO-cause')); return; }
      if (options.stderr) child.stderr.write(options.stderr);
      child.stdout.write(options.output ?? response({ tools: [TOOL] }));
      child.emit('close', options.code ?? 0);
    });
    return child;
  };
  return { records, spawn };
}

test('real runner boundary uses minimal environment, no shell, stdin token and one fixed executable', async t => {
  const { profile } = fixture(t), fake = fakeSpawn();
  const input = JSON.stringify({ version: 1, operation: 'catalog', authorization: AUTH }) + '\n';
  const output = await createSSHRunner(fake.spawn)(profile, input, AbortSignal.timeout(1000), SSH_RESPONSE_LIMIT);
  assert.equal(JSON.parse(output).version, 1); assert.equal(fake.records.length, 1);
  const record = fake.records[0];
  assert.equal(record.executable, '/usr/bin/ssh'); assert.equal(record.config.shell, false);
  assert.deepEqual(record.config.env, { PATH: '/usr/bin:/bin', LANG: 'C' });
  assert.deepEqual(record.config.stdio, ['pipe', 'pipe', 'pipe']); assert.equal(record.input, input);
  assert.ok(!JSON.stringify(record.args).includes(AUTH));
});

test('runner bounds stdout/stderr, maps exit64, handles abort without raw diagnostics', async t => {
  const { profile } = fixture(t);
  for (const [options, expected] of [[{ code: 64, output: Buffer.from('{}') }, 'INVALID_ARGUMENT'], [{ code: 255, stderr: 'synthetic-secret', output: Buffer.from('{}') }, 'UNAVAILABLE'], [{ output: Buffer.alloc(65) }, 'UNAVAILABLE'], [{ stderr: 'x'.repeat(8193) }, 'UNAVAILABLE']]) {
    const fake = fakeSpawn(options);
    await assert.rejects(createSSHRunner(fake.spawn)(profile, '{}', AbortSignal.timeout(1000), 64), error => error.code === expected && !String(error).includes('synthetic-secret'));
  }
  const stalled = fakeSpawn({ stall: true }), abort = new AbortController();
  const pending = createSSHRunner(stalled.spawn)(profile, '{}', abort.signal, 64);
  abort.abort(); await assert.rejects(pending); assert.deepEqual(stalled.records[0].kills, ['SIGTERM']);
  const noSpawn = fakeSpawn(), pre = new AbortController(); pre.abort();
  await assert.rejects(createSSHRunner(noSpawn.spawn)(profile, '{}', pre.signal, 64));
  assert.equal(noSpawn.records.length, 0);
});

test('all SSH pipe errors are consumed, terminate the child and expose only a generic error', async t => {
  const { profile } = fixture(t);
  for (const pipeError of ['stdin', 'stdout', 'stderr']) {
    const fake = fakeSpawn({ pipeError });
    await assert.rejects(createSSHRunner(fake.spawn)(profile, '{}', AbortSignal.timeout(1000), 64), error =>
      error.code === 'UNAVAILABLE' && !String(error).includes('synthetic-private-IO-cause'));
    assert.deepEqual(fake.records[0].kills, ['SIGTERM']);
  }
});
