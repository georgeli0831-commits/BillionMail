import assert from 'node:assert/strict';
import test from 'node:test';
import { CoreClient, coreOrigin } from '../dist/core-client.js';
import { backend, json, TOKEN_A, TOOL } from './fixtures.mjs';

test('core origin accepts only literal loopback plus a fixed positive port', () => {
  assert.equal(coreOrigin().origin, 'http://127.0.0.1:18951');
  for (const origin of ['https://127.0.0.1:1', 'http://localhost:1', 'http://127.0.0.1:0',
    'http://127.0.0.1:65536', 'http://127.0.0.1:1/', 'http://127.0.0.1:1/other',
    'http://x@127.0.0.1:1', 'http://127.0.0.1:1?x=1', 'http://127.0.0.1:01', 'http://2130706433:1']) {
    assert.throws(() => new CoreClient(origin), /loopback/);
  }
});

test('core adapter preserves catalog schema and forwards only fixed calls', async t => {
  const stub = await backend(); t.after(stub.close);
  const core = new CoreClient(stub.origin);
  assert.deepEqual((await core.catalog(`Bearer ${TOKEN_A}`)).tools, [TOOL]);
  const args = { nested: { unchanged: ['{{value}}', 42] } };
  assert.deepEqual(await core.call(`Bearer ${TOKEN_A}`, 'name_not_defined_in_node', args), { client: 'A', echo: args });
  assert.deepEqual(stub.records.map(r => [r.method, r.path]), [
    ['GET', '/api/okwhip/agent/v1/catalog'], ['POST', '/api/okwhip/agent/v1/call'],
  ]);
  assert.deepEqual(stub.records[1].body, { tool: 'name_not_defined_in_node', arguments: args });
});

test('backend refusals expose only closed safe codes and never private errors', async t => {
  let code = 'RATE_LIMITED';
  const secret = 'private SQL recipient@example.invalid token never expose';
  const stub = await backend((_record, res) => { json(res, { error: { code, message: secret } }, 429); return true; });
  t.after(stub.close);
  const core = new CoreClient(stub.origin);
  await assert.rejects(core.catalog(`Bearer ${TOKEN_A}`), error => error.code === 'RATE_LIMITED' && !String(error).includes(secret));
  for (const known of ['NOT_CONFIGURED', 'STORAGE_RIGHTS_REQUIRED', 'BUDGET_REACHED', 'CONTACT_BLOCKED']) {
    code = known;
    await assert.rejects(core.call(`Bearer ${TOKEN_A}`, 'sourcing_search_discover', {}), error => error.code === known && !String(error).includes(secret));
  }
  code = secret;
  await assert.rejects(core.call(`Bearer ${TOKEN_A}`, 'x', {}), error => error.code === 'UNAVAILABLE' && !String(error).includes(secret));
});

test('redirect is never followed and response/request sizes are bounded', async t => {
  let trapHits = 0;
  const trap = await backend(() => { trapHits++; return false; }); t.after(trap.close);
  let mode = 'redirect';
  const stub = await backend((_record, res) => {
    if (mode === 'redirect') { res.writeHead(307, { Location: trap.origin }); res.end('{}'); }
    else { res.writeHead(200, { 'Content-Type': 'application/json' }); res.write(' '.repeat(9 * 1024 * 1024)); res.end(' '.repeat(9 * 1024 * 1024)); }
    return true;
  }); t.after(stub.close);
  const core = new CoreClient(stub.origin);
  await assert.rejects(core.catalog(`Bearer ${TOKEN_A}`));
  assert.equal(trapHits, 0);
  mode = 'large';
  await assert.rejects(core.catalog(`Bearer ${TOKEN_A}`));
  const before = stub.records.length;
  await assert.rejects(core.call(`Bearer ${TOKEN_A}`, 'x', { large: 'x'.repeat(4 * 1024 * 1024 + 8192) }), error => error.code === 'INVALID_ARGUMENT');
  assert.equal(stub.records.length, before);
});

test('bounded source rows and legal multi-megabyte evidence results pass unchanged', async t => {
  const evidence = { excerpt: '字'.repeat(500000) };
  const stub = await backend((_record, res) => { json(res, { result: evidence }); return true; });
  t.after(stub.close);
  const core = new CoreClient(stub.origin);
  assert.deepEqual(await core.call(`Bearer ${TOKEN_A}`, 'sourcing_import_commit', { rows: ['x'.repeat(60000)] }), evidence);
  assert.equal(stub.records.length, 1);
});

test('backend timeout and caller cancellation abort actual loopback requests', async t => {
  const stub = await backend(() => true); t.after(stub.close);
  const core = new CoreClient(stub.origin, 40);
  const start = Date.now();
  await assert.rejects(core.catalog(`Bearer ${TOKEN_A}`));
  assert.ok(Date.now() - start < 1000);
  const abort = new AbortController();
  const pending = new CoreClient(stub.origin).call(`Bearer ${TOKEN_A}`, 'x', {}, abort.signal);
  abort.abort();
  await assert.rejects(pending);
});
