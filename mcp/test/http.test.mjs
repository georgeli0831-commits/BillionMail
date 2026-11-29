import assert from 'node:assert/strict';
import test from 'node:test';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';
import { backend, closeHttp, eventually, httpClient, json, rawRequest, TOKEN_A, TOKEN_B, TOOL } from './fixtures.mjs';

test('official SDK HTTP client initializes, lists Go schema, calls and separates clients', async t => {
  let current = TOOL;
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/catalog')) { json(res, { tools: [current] }); return true; }
  }); t.after(stub.close);
  const server = await startHttp(new CoreClient(stub.origin), 0); t.after(() => closeHttp(server));
  assert.equal(server.address().address, '127.0.0.1');
  const a = await httpClient(server, TOKEN_A); t.after(() => a.close());
  const b = await httpClient(server, TOKEN_B); t.after(() => b.close());
  assert.deepEqual((await a.listTools()).tools, [TOOL]);
  const [ra, rb] = await Promise.all([
    a.callTool({ name: TOOL.name, arguments: { nested: { source: 'A' } } }),
    b.callTool({ name: TOOL.name, arguments: { nested: { source: 'B' } } }),
  ]);
  assert.equal(ra.structuredContent.client, 'A');
  assert.equal(rb.structuredContent.client, 'B');
  current = { ...TOOL, description: 'changed by Go, not cached by Node' };
  assert.deepEqual((await a.listTools()).tools, [current]);
  assert.ok(stub.records.every(r => [TOKEN_A, TOKEN_B].includes(r.authorization.replace(/^Bearer /, ''))));
});

test('Host and Origin reject independently before contacting Go; path/method/body stay bounded', async t => {
  const stub = await backend(); t.after(stub.close);
  const server = await startHttp(new CoreClient(stub.origin), 0); t.after(() => closeHttp(server));
  const local = `127.0.0.1:${server.address().port}`;
  for (const headers of [{ Host: 'outside.invalid' }, { Host: local, Origin: 'https://outside.invalid' }, { Host: 'outside.invalid', Origin: `http://${local}` }]) {
    assert.equal((await rawRequest(server, { headers })).status, 403);
  }
  assert.equal(stub.records.length, 0);
  const response = await rawRequest(server, { method: 'GET' });
  assert.equal(response.status, 405); assert.equal(response.headers.allow, 'POST');
  assert.equal((await rawRequest(server, { path: '/api/okwhip/mcp/extra' })).status, 404);
  assert.equal((await rawRequest(server, { headers: { 'Content-Length': 4 * 1024 * 1024 + 8192 }, body: 'x'.repeat(4 * 1024 * 1024 + 8192) })).status, 413);
  assert.equal((await rawRequest(server, { body: 'not-json' })).status, 400);
  assert.equal((await rawRequest(server, { headers: { Authorization: ['Bearer a', 'Bearer b'] } })).status, 400);
  assert.equal(stub.records.length, 0);
});

test('same-origin requests are allowed, while Go auth refusals stay generic', async t => {
  const stub = await backend(); t.after(stub.close);
  const server = await startHttp(new CoreClient(stub.origin), 0); t.after(() => closeHttp(server));
  const headers = { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', Origin: `http://127.0.0.1:${server.address().port}` };
  const body = JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: '2025-11-25', capabilities: {}, clientInfo: { name: 'synthetic', version: 'test' } } });
  const valid = await rawRequest(server, { headers: { ...headers, Authorization: `Bearer ${TOKEN_A}` }, body });
  assert.equal(valid.status, 200);
  assert.equal(valid.headers['mcp-session-id'], undefined);
  const invalid = await rawRequest(server, { headers: { ...headers, Cookie: `pretend-session=${TOKEN_A}` }, body });
  assert.equal(invalid.status, 401);
  assert.equal(JSON.parse(invalid.body).error.data.safe_code, 'UNAUTHORIZED');
  assert.ok(!invalid.body.includes('private internal'));
  assert.equal(stub.records.at(-1).authorization, '');
});

test('unknown tool is delegated to Go; business errors do not leak causes', async t => {
  let calls = 0;
  const secret = 'secret SQL input@example.invalid';
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/call')) { calls++; json(res, { error: { code: 'FORBIDDEN', message: secret } }, 403); return true; }
  }); t.after(stub.close);
  const server = await startHttp(new CoreClient(stub.origin), 0); t.after(() => closeHttp(server));
  const client = await httpClient(server); t.after(() => client.close());
  const result = await client.callTool({ name: 'unknown_not_a_local_tool', arguments: {} });
  assert.equal(calls, 1); assert.equal(result.isError, true);
  assert.match(result.content[0].text, /FORBIDDEN/);
  assert.ok(!JSON.stringify(result).includes(secret));
});

test('SDK client close cancels an in-flight backend request and allows a new client', async t => {
  let started = false, disconnected = false;
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/call')) { started = true; res.on('close', () => { disconnected = true; }); return true; }
  }); t.after(stub.close);
  const server = await startHttp(new CoreClient(stub.origin), 0); t.after(() => closeHttp(server));
  const client = await httpClient(server); t.after(() => client.close());
  const pending = client.callTool({ name: TOOL.name, arguments: {} }).catch(() => undefined);
  await eventually(() => started);
  await client.close();
  await eventually(() => disconnected);
  await pending;
  const fresh = await httpClient(server, TOKEN_B); t.after(() => fresh.close());
  assert.deepEqual((await fresh.listTools()).tools, [TOOL]);
});

test('stateless HTTP listener restarts without retaining a client or catalog', async t => {
  const stub = await backend(); t.after(stub.close);
  const core = new CoreClient(stub.origin);
  const first = await startHttp(core, 0);
  const port = first.address().port;
  const client = await httpClient(first);
  assert.deepEqual((await client.listTools()).tools, [TOOL]);
  await client.close();
  await closeHttp(first);
  const second = await startHttp(core, port); t.after(() => closeHttp(second));
  const fresh = await httpClient(second, TOKEN_B); t.after(() => fresh.close());
  assert.deepEqual((await fresh.listTools()).tools, [TOOL]);
});
