import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { CallToolResultSchema, LATEST_PROTOCOL_VERSION } from '@modelcontextprotocol/sdk/types.js';
import { backend, eventually, json, TOKEN_A, TOOL } from './fixtures.mjs';

const entry = fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url));
const environment = origin => ({ BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: origin, BILLIONMAIL_OKWHIP_MCP_TOKEN: TOKEN_A });

test('official SDK stdio client initializes, lists, calls and closes with clean diagnostics', async t => {
  const stub = await backend(); t.after(stub.close);
  const transport = new StdioClientTransport({ command: process.execPath, args: [entry], env: environment(stub.origin), stderr: 'pipe' });
  let stderr = '';
  transport.stderr.on('data', chunk => { stderr += chunk; });
  const client = new Client({ name: 'synthetic-stdio-client', version: 'test' });
  const errors = [];
  client.onerror = error => errors.push(String(error));
  t.after(() => client.close());
  await client.connect(transport);
  assert.deepEqual((await client.listTools()).tools, [TOOL]);
  const result = await client.callTool({ name: TOOL.name, arguments: { nested: { text: '{{Preserve}}' } } });
  assert.equal(result.structuredContent.client, 'A');
  assert.equal(result.structuredContent.echo.nested.text, '{{Preserve}}');
  await client.close();
  assert.equal(transport.pid, null);
  assert.equal(stderr, '');
  assert.deepEqual(errors, []);
});

test('stdio SDK explicit cancellation aborts its active Go request', async t => {
  let started = false, disconnected = false;
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/call')) { started = true; res.on('close', () => { disconnected = true; }); return true; }
  }); t.after(stub.close);
  const transport = new StdioClientTransport({ command: process.execPath, args: [entry], env: environment(stub.origin), stderr: 'pipe' });
  const client = new Client({ name: 'synthetic-cancellation-client', version: 'test' });
  t.after(() => client.close());
  await client.connect(transport);
  const abort = new AbortController();
  const pending = client.callTool({ name: TOOL.name, arguments: {} }, CallToolResultSchema, { signal: abort.signal });
  const rejected = assert.rejects(pending);
  await eventually(() => started);
  abort.abort();
  await rejected;
  await eventually(() => disconnected);
  assert.deepEqual((await client.listTools()).tools, [TOOL]);
});

test('stdio stdout contains JSON-RPC only and hides backend credential/error probes', async t => {
  const secret = 'private backend error contains synthetic-token-secret';
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/call')) { json(res, { error: { code: 'FORBIDDEN', message: secret } }, 403); return true; }
  }); t.after(stub.close);
  const child = spawn(process.execPath, [entry], { env: environment(stub.origin), stdio: ['pipe', 'pipe', 'pipe'] });
  t.after(() => child.kill());
  let stdout = '', stderr = '';
  child.stdout.on('data', chunk => { stdout += chunk; });
  child.stderr.on('data', chunk => { stderr += chunk; });
  child.stdin.on('error', () => undefined);
  const send = value => child.stdin.write(JSON.stringify(value) + '\n');
  send({ jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: LATEST_PROTOCOL_VERSION, capabilities: {}, clientInfo: { name: 'raw-synthetic', version: 'test' } } });
  await eventually(() => stdout.includes('"id":1'));
  send({ jsonrpc: '2.0', method: 'notifications/initialized' });
  send({ jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'go_must_refuse_this', arguments: {} } });
  await eventually(() => stdout.includes('"id":2'));
  child.stdin.end();
  await once(child, 'exit', { signal: AbortSignal.timeout(2000) });
  const messages = stdout.trim().split('\n').map(line => JSON.parse(line));
  assert.equal(messages.length, 2);
  assert.ok(messages.every(message => message.jsonrpc === '2.0'));
  assert.equal(messages[1].result.isError, true);
  assert.ok(!stdout.includes(secret) && !stdout.includes(TOKEN_A));
  assert.equal(stderr, '');
});

test('official stdio buffer limit rejects an oversized frame without printing it', async t => {
  const child = spawn(process.execPath, [entry], { env: environment('http://127.0.0.1:1'), stdio: ['pipe', 'pipe', 'pipe'] });
  t.after(() => child.kill());
  let stdout = '', stderr = '';
  child.stdout.on('data', chunk => { stdout += chunk; });
  child.stderr.on('data', chunk => { stderr += chunk; });
  child.stdin.on('error', () => undefined);
  child.stdin.end('private-frame-probe-' + 'x'.repeat(4 * 1024 * 1024 + 8192));
  const [code] = await once(child, 'exit', { signal: AbortSignal.timeout(2000) });
  assert.equal(code, 1);
  assert.equal(stdout, '');
  assert.equal(stderr, 'BillionMail MCP input rejected.\n');
});

test('SSH mode refuses conflicting transports and plaintext env credentials before any SSH launch', async () => {
  const ssh = { BILLIONMAIL_OKWHIP_MCP_SSH_PROFILE_FILE: '/synthetic/not-read/profile.json' };
  const cases = [
    { ...ssh, BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: 'http://127.0.0.1:1' },
    { ...ssh, BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE: '/synthetic/not-read/docker.json' },
    { ...ssh },
    { ...ssh, BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: '/synthetic/not-read/token', BILLIONMAIL_OKWHIP_MCP_TOKEN: 'synthetic-env-token' },
  ];
  for (const env of cases) {
    const child = spawn(process.execPath, [entry], { env, stdio: ['pipe', 'pipe', 'pipe'] });
    let stdout = '', stderr = '';
    child.stdout.on('data', chunk => { stdout += chunk; });
    child.stderr.on('data', chunk => { stderr += chunk; });
    const [code] = await once(child, 'exit', { signal: AbortSignal.timeout(2000) });
    assert.equal(code, 1); assert.equal(stdout, '');
    assert.equal(stderr, 'BillionMail MCP transport failed to start.\n');
  }
});
