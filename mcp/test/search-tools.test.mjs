import assert from 'node:assert/strict';
import { mkdtempSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { backend, json, TOKEN_A } from './fixtures.mjs';

test('SDK token-file stdio preserves the Go search catalog, budget and explicit paid-preview contract', async t => {
  const tools = ['sourcing_search_config_status', 'sourcing_search_preview'].map(name => ({ name, description: 'Synthetic Go contract fixture', inputSchema: { type: 'object', additionalProperties: false } }));
  const budget = { configured: true, daily_limit: 5, reserved_attempts: 1, remaining_attempts: 4, reset_at: 100000, unit: 'local_client_attempt_reservations' };
  const stub = await backend((record, res) => {
    if (record.path.endsWith('/catalog')) { json(res, { tools }); return true; }
    const status = record.body.tool === tools[0].name;
    json(res, { result: status ? { providers: [{ provider: 'brave', enabled: true, hasApiKey: true, storageRightsConfirmed: false, status: 'configured' }], local_budget: budget, provider_account_balance: 'unknown', provider_network_requests: 0 }
      : { preview: { provider: 'brave', ephemeral: true, requests_used: 1, results: [{ url: 'https://company.example.test', title: 'Synthetic', description: 'Unverified public source' }] }, local_budget: budget, may_charge: true, automatic_retry: false, billing_after_cancel: 'unknown' } });
    return true;
  }); t.after(stub.close);
  const directory = mkdtempSync(path.join(realpathSync(tmpdir()), 'mcp-search-stdio-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const token = path.join(directory, 'token'); writeFileSync(token, TOKEN_A, { mode: 0o600 });
  const transport = new StdioClientTransport({ command: process.execPath, args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))], env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: stub.origin, BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: token }, stderr: 'pipe' });
  let stderr = ''; transport.stderr.on('data', value => { stderr += value; });
  const client = new Client({ name: 'synthetic-search-client', version: 'test' }); t.after(() => client.close());
  await client.connect(transport);
  assert.deepEqual((await client.listTools()).tools, tools);
  const status = await client.callTool({ name: tools[0].name, arguments: {} });
  assert.equal(status.structuredContent.provider_network_requests, 0);
  assert.equal(status.structuredContent.provider_account_balance, 'unknown');
  assert.equal(Object.hasOwn(status.structuredContent.providers[0], 'apiKey'), false);
  const arguments_ = { provider: 'brave', query: 'synthetic distributor', count: 2, confirm: true, request_id: 'synthetic-request-123' };
  const preview = await client.callTool({ name: tools[1].name, arguments: arguments_ });
  assert.equal(preview.structuredContent.preview.ephemeral, true);
  assert.equal(preview.structuredContent.local_budget.unit, 'local_client_attempt_reservations');
  assert.equal(preview.structuredContent.may_charge, true);
  assert.equal(preview.structuredContent.automatic_retry, false);
  assert.equal(preview.structuredContent.billing_after_cancel, 'unknown');
  assert.deepEqual(stub.records.at(-1).body.arguments, arguments_);
  await client.close(); assert.equal(stderr, '');
});
