// Synthetic engineering acceptance against the actual Go/PG adapter.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';

const clients = [];
let passed = false;
let stage = 'connect';
let stderr = '';
const names = ['email_draft_create', 'email_draft_get', 'email_draft_update'];
async function invoke(client, name, args, code) {
  const result = await client.callTool({ name, arguments: args });
  if (code) { assert.equal(result.isError, true); assert.equal(JSON.parse(result.content[0].text).safe_code, code); return; }
  assert.notEqual(result.isError, true);
  return result.structuredContent ?? JSON.parse(result.content[0].text);
}
try {
  for (const token of [process.env.UM_DRAFT_TOKEN, process.env.UM_OTHER_DRAFT_TOKEN, process.env.UM_OLD_TOKEN]) {
    const transport = new StdioClientTransport({ command: process.execPath, args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))], env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: process.env.UM_ACTUAL_CORE_ORIGIN, BILLIONMAIL_OKWHIP_MCP_TOKEN: token }, stderr: 'pipe' });
    transport.stderr.on('data', chunk => { stderr += chunk; });
    const client = new Client({ name: 'untrusted-desktop-label', version: 'engineering' });
    clients.push(client); await client.connect(transport);
  }
  const [first, second, old] = clients;
  assert.deepEqual((await first.listTools()).tools.map(tool => tool.name).sort(), [...names].sort());
  assert.equal((await old.listTools()).tools.some(tool => names.includes(tool.name)), false);
  stage = 'create-replay-read';
  const html = '<table><tr><td><img src="https://example.invalid/food.jpg" alt="Food preparation"></td></tr></table><a href="{{ UnsubscribeURL . }}">Unsubscribe</a>';
  const input = { name: 'SDK synthetic draft', html, idempotency_key: 'sdk-draft-create-1' };
  const created = await invoke(first, names[0], input);
  assert.equal(created.html, html); assert.equal(created.created, true); assert.equal(created.delivery_enabled, false);
  const replay = await invoke(first, names[0], input);
  assert.equal(replay.template_id, created.template_id); assert.equal(replay.created, false);
  assert.equal((await invoke(first, names[1], { draft_id: created.draft_id })).html, html);
  await invoke(second, names[1], { draft_id: created.draft_id }, 'FORBIDDEN');
  await invoke(old, names[0], input, 'FORBIDDEN');
  stage = 'conditional-update-and-denials';
  const update = { draft_id: created.draft_id, idempotency_key: 'sdk-update-key-1', expected_version: created.version, expected_hash: created.revision_hash, name: created.name, html: html + '<p>Updated</p>' };
  const revised = await invoke(first, names[2], update);
  assert.equal(revised.version, 2); assert.equal(revised.html, update.html);
  assert.equal((await invoke(first, names[2], update)).template_id, revised.template_id);
  assert.notEqual(revised.template_id, created.template_id);
  assert.equal(revised.draft_id, created.draft_id);
  await invoke(first, names[2], { ...update, idempotency_key: 'sdk-update-stale-key-2' }, 'CONFLICT');
  for (const tool of ['send_mail', 'settings_get', 'sourcing_search_preview', 'sourcing_ai_start', 'sourcing_contacts_add']) await invoke(first, tool, {}, 'FORBIDDEN');
  assert.equal(stderr, ''); passed = true;
} catch { process.exitCode = 1; }
finally { await Promise.allSettled(clients.map(client => client.close())); }
if (passed) process.stdout.write(JSON.stringify({ engineering: true, synthetic_only: true, actual_go_postgres: true, tools: names.length, old_token_write_denied: true, cross_client_denied: true, conditional_conflict: true, provider_calls: 0, messages_sent: 0, desktop_clients_verified: false })+'\n');
else { process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage })+'\n'); process.exitCode = 1; }
