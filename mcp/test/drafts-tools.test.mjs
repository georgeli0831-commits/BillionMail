import assert from 'node:assert/strict';
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { backend, json, TOKEN_A } from './fixtures.mjs';

// Transport contract only: Go/PG authorization and persistence have their own
// actual-core test. This fixture must never be reported as real desktop proof.
test('SDK forwards the draft-only catalog, HTML and conditional revisions without route escalation or retry', async t => {
  const names = ['email_draft_create', 'email_draft_get', 'email_draft_update'];
  const tools = names.map(name => ({ name, description: 'Synthetic Go draft contract', inputSchema: { type: 'object', additionalProperties: false }, annotations: { openWorldHint: false, readOnlyHint: name === names[1] } }));
  const html = '<table><tr><td><img src="https://example.invalid/image.jpg" alt="Culinary product"><a href="{{ UnsubscribeURL . }}">Unsubscribe</a></td></tr></table>';
  const snapshot = { draft_id: 9, template_id: 37, template_name: 'Synthetic draft [MCP draft 9 v1]', name: 'Synthetic draft', html, version: 1, revision_hash: 'a'.repeat(64), html_sha256: 'b'.repeat(64), created: false, delivery_enabled: false };
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/catalog')) { json(res, { tools }); return true; }
    if (!names.includes(record.body.tool)) { json(res, { error: { code: 'FORBIDDEN', message: 'Synthetic private error' } }, 403); return true; }
    if (record.body.tool === names[2]) { json(res, { error: { code: 'CONFLICT' } }, 409); return true; }
    json(res, { result: { ...snapshot, created: record.body.tool === names[0] } }); return true;
  }); t.after(stub.close);
  const directory = mkdtempSync(path.join(realpathSync(tmpdir()), 'mcp-draft-contract-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const token = path.join(directory, 'token'); writeFileSync(token, TOKEN_A, { mode: 0o600 });
  const transport = new StdioClientTransport({ command: process.execPath, args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))], env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: stub.origin, BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: token }, stderr: 'pipe' });
  let stderr = ''; transport.stderr.on('data', value => { stderr += value; });
  const client = new Client({ name: 'untrusted-draft-client-label', version: 'test' }); t.after(() => client.close());
  await client.connect(transport);
  assert.deepEqual((await client.listTools()).tools, tools);
  const input = { name: snapshot.name, html, idempotency_key: 'synthetic-draft-create' };
  const created = await client.callTool({ name: names[0], arguments: input });
  assert.equal(created.structuredContent.html, html);
  assert.equal(created.structuredContent.delivery_enabled, false);
  assert.deepEqual(stub.records.at(-1).body.arguments, input);
  const read = await client.callTool({ name: names[1], arguments: { draft_id: 9 } });
  assert.equal(read.structuredContent.revision_hash, snapshot.revision_hash);
  const before = stub.records.length;
  const conflict = await client.callTool({ name: names[2], arguments: { draft_id: 9, idempotency_key: 'sdk-update-key-1', expected_version: 1, expected_hash: snapshot.revision_hash, name: snapshot.name, html: '<p>New</p>' } });
  assert.equal(conflict.isError, true);
  assert.equal(JSON.parse(conflict.content[0].text).safe_code, 'CONFLICT');
  assert.equal(stub.records.length, before + 1);
  const denied = await client.callTool({ name: 'send_mail', arguments: {} });
  assert.equal(denied.isError, true);
  assert.equal(JSON.parse(denied.content[0].text).safe_code, 'FORBIDDEN');
  assert.equal(stub.records.every(record => record.path === '/api/okwhip/agent/v1/catalog' || record.path === '/api/okwhip/agent/v1/call'), true);
  assert.equal(JSON.stringify(denied).includes('Synthetic private'), false);
  await client.close(); assert.equal(stderr, '');
});
