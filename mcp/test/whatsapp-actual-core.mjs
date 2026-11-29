// Node SDK engineering verification; no desktop client or WhatsApp provider.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';

const names = ['metadata', 'identities_list', 'identities_get', 'identities_create',
  'identities_consent', 'identities_block', 'notes_add', 'drafts_save',
  'tasks_save', 'tasks_complete', 'timeline_list', 'drafts_list', 'tasks_list'];
let stage = 'setup', server, httpClient, stdioClient, stderr = '', passed = false;
async function invoke(client, name, args, expectedError) {
  stage = `tool-${name}${expectedError ? '-expected-refusal' : ''}`;
  const response = await client.callTool({ name: `whatsapp_${name}`, arguments: args });
  if (expectedError) {
    assert.equal(response.isError, true);
    assert.equal(JSON.parse(response.content[0].text).safe_code, expectedError);
    return;
  }
  assert.notEqual(response.isError, true);
  return response.structuredContent ?? JSON.parse(response.content[0].text);
}
try {
  assert.equal(process.versions.node.split('.')[0], '24');
  const origin = process.env.UM_ACTUAL_CORE_ORIGIN;
  const companyID = Number(process.env.W1_ACTUAL_COMPANY_ID);
  const tokenHTTP = process.env.UM_ACTUAL_TOKEN_HTTP;
  const tokenStdio = process.env.UM_ACTUAL_TOKEN_STDIO;
  assert.ok(origin && companyID > 0 && tokenHTTP && tokenStdio && tokenHTTP !== tokenStdio);
  server = await startHttp(new CoreClient(origin), 0);
  httpClient = new Client({ name: 'synthetic-wa-http', version: 'engineering' });
  await httpClient.connect(new StreamableHTTPClientTransport(
    new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`),
    { requestInit: { headers: { Authorization: `Bearer ${tokenHTTP}` }, redirect: 'error' } },
  ));
  stdioClient = new Client({ name: 'synthetic-wa-stdio', version: 'engineering' });
  const transport = new StdioClientTransport({ command: process.execPath,
    args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))],
    env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: origin, BILLIONMAIL_OKWHIP_MCP_TOKEN: tokenStdio }, stderr: 'pipe' });
  transport.stderr.on('data', chunk => { stderr += chunk; });
  await stdioClient.connect(transport);
  const ids = [];
  for (const [client, label] of [[httpClient, 'http'], [stdioClient, 'stdio']]) {
    stage = `catalog-${label}`;
    const { tools } = await client.listTools();
    assert.deepEqual(tools.map(tool => tool.name).sort(), names.map(name => `whatsapp_${name}`).sort());
    for (const tool of tools) {
      assert.equal(tool.inputSchema.additionalProperties, false);
      assert.equal(tool.annotations.openWorldHint, false);
    }
    const metadata = await invoke(client, 'metadata', {});
    assert.equal(metadata.can_send, false);
    assert.equal(metadata.connection_status, 'not_configured');
    assert.equal(metadata.official_window_status, 'unknown');
    stage = `manual-workflow-${label}`;
    const creation = { identity: { company_id: companyID, account_ref: `synthetic-${label}`,
      user_id: `synthetic-person-${label}`, phone: '', display_name: 'Synthetic SDK buyer', notes: '' },
    idempotency_key: `sdk-wa-create-${label}` };
    const created = await invoke(client, 'identities_create', creation);
    assert.deepEqual(await invoke(client, 'identities_create', creation), created);
    const id = created.identity.id;
    ids.push(id);
    assert.equal(created.identity.consent_status, 'unknown');
    const draft = { id, version: 1, draft: { id: 0, version: 0, kind: 'text', purpose: 'service',
      text: 'Synthetic internal service reply', caption: '', image_url: '', language: 'en' },
    idempotency_key: `sdk-wa-draft-${label}` };
    await invoke(client, 'drafts_save', draft);
    const claimed = Math.floor(Date.now() / 1000) - 3600;
    await invoke(client, 'notes_add', { id, version: 2, note: { direction: 'inbound',
      text: 'Synthetic manually claimed inbound', occurred_at: claimed }, idempotency_key: `sdk-wa-note-${label}` });
    const task = await invoke(client, 'tasks_save', { id, version: 3,
      task: { id: 0, version: 0, title: 'Synthetic internal follow-up', due_at: 0 },
      idempotency_key: `sdk-wa-task-${label}` });
    await invoke(client, 'tasks_complete', { id, version: 4, task_id: task.related_id,
      task_version: 1, idempotency_key: `sdk-wa-complete-${label}` });
    const page = { id, limit: 50, offset: 0 };
    const timeline = await invoke(client, 'timeline_list', page);
    assert.equal(timeline.total, 5);
    assert.ok(timeline.list.every(event => event.source === 'manual' && event.created_at > 0));
    assert.equal((await invoke(client, 'drafts_list', page)).list[0].purpose, 'service');
    assert.equal((await invoke(client, 'tasks_list', { ...page, status: 'done' })).total, 1);
    const current = await invoke(client, 'identities_get', { id });
    assert.equal(current.identity.official_window_status, 'unknown');
    assert.equal(current.identity.last_official_inbound_at, 0);
    assert.equal(current.identity.official_window_expires_at, 0);
    const listing = await invoke(client, 'identities_list', { company_id: companyID, query: '',
      consent_status: '', blocked_only: false, limit: 50, offset: 0 });
    assert.ok(listing.list.some(identity => identity.id === id));
    await invoke(client, 'identities_consent', { id, version: 5, consent: { status: 'opted_out',
      source: 'Synthetic explicit exit', at: Math.floor(Date.now() / 1000) }, idempotency_key: `sdk-wa-exit-${label}` });
    const blocked = await invoke(client, 'identities_block', { id, version: 6,
      reason: 'Synthetic do not contact', idempotency_key: `sdk-wa-block-${label}` });
    assert.equal(blocked.identity.version, 7);
    assert.equal(blocked.identity.draft_allowed, false);
    await invoke(client, 'drafts_save', { ...draft, version: 7,
      idempotency_key: `sdk-wa-blocked-draft-${label}` }, 'CONTACT_BLOCKED');
  }
  stage = 'shared-workspace-cross-read';
  assert.equal((await invoke(httpClient, 'identities_get', { id: ids[1] })).identity.id, ids[1]);
  assert.equal((await invoke(stdioClient, 'identities_get', { id: ids[0] })).identity.id, ids[0]);
  assert.equal(stderr, '');
  passed = true;
} catch { process.exitCode = 1; }
finally {
  const closed = await Promise.allSettled([httpClient?.close(), stdioClient?.close()]);
  if (closed.some(result => result.status === 'rejected')) { passed = false; stage = 'cleanup'; }
  if (server) {
    try { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)); }
    catch { passed = false; stage = 'cleanup'; }
  }
}
if (passed) {
  process.stdout.write(JSON.stringify({ engineering: true, transports: ['streamable-http', 'stdio'],
    successful_tools_per_client: 13, explicit_scopes_per_client: 13, shared_workspace_cross_read: true,
    service_drafts_only: true, provider_connected: false, desktop_clients_verified: false }) + '\n');
} else {
  process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage,
    desktop_clients_verified: false }) + '\n');
  process.exitCode = 1;
}
