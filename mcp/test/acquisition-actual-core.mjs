// Real SDK HTTP/stdio against Go and isolated PG; not desktop acceptance.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';
let stage = 'setup', server, httpClient, stdioClient, stderr = '', passed = false;
const tools = ['start', 'get', 'results'].map(action => `whatsapp_acquisition_${action}`);
async function invoke(client, action, args) {
  stage = action;
  const r = await client.callTool({ name: `whatsapp_acquisition_${action}`, arguments: args });
  assert.notEqual(r.isError, true);
  return r.structuredContent ?? JSON.parse(r.content[0].text);
}
try {
  assert.equal(process.versions.node.split('.')[0], '24');
  const origin = process.env.UM_ACTUAL_CORE_ORIGIN;
  const input = JSON.parse(process.env.W2_ACTUAL_START_INPUT);
  const tokenHTTP = process.env.UM_ACTUAL_TOKEN_HTTP;
  const tokenStdio = process.env.UM_ACTUAL_TOKEN_STDIO;
  assert.ok(origin && tokenHTTP && tokenStdio && tokenHTTP !== tokenStdio);
  server = await startHttp(new CoreClient(origin), 0);
  httpClient = new Client({ name: 'synthetic-w2-http', version: 'engineering' });
  await httpClient.connect(new StreamableHTTPClientTransport(new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`), { requestInit: { headers: { Authorization: `Bearer ${tokenHTTP}` }, redirect: 'error' } }));
  stdioClient = new Client({ name: 'synthetic-w2-stdio', version: 'engineering' });
  const transport = new StdioClientTransport({ command: process.execPath, args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))], env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: origin, BILLIONMAIL_OKWHIP_MCP_TOKEN: tokenStdio }, stderr: 'pipe' });
  transport.stderr.on('data', chunk => { stderr += chunk; });
  await stdioClient.connect(transport);
  const ids = [];
  for (const [client, label] of [[httpClient, 'http'], [stdioClient, 'stdio']]) {
    stage = `catalog-${label}`;
    const catalog = await client.listTools();
    assert.deepEqual(catalog.tools.map(t => t.name).sort(), [...tools].sort());
    assert.ok(catalog.tools.every(t => t.inputSchema.additionalProperties === false && t.annotations.openWorldHint === false));
    const args = { input, limit: 50, idempotency_key: `sdk-w2-${label}-start` };
    const started = await invoke(client, 'start', args);
    assert.deepEqual(await invoke(client, 'start', args), started);
    assert.equal(started.hits.length, 1);
    const contact = started.hits[0].channel_contacts.contacts[0];
    assert.equal(contact.kind, 'whatsapp_url');
    assert.equal(contact.platform_verified, false);
    assert.equal(contact.consent_status, 'consent_unknown');
    assert.equal(contact.source_status, 'source_unverified');
    const id = started.run.id; ids.push(id);
    assert.equal((await invoke(client, 'get', { run_id: id })).id, id);
    assert.equal((await invoke(client, 'results', { run_id: id, cursor: '', limit: 50 })).hits[0].company_id, started.hits[0].company_id);
  }
  stage = 'cross-read';
  assert.equal((await invoke(httpClient, 'get', { run_id: ids[1] })).id, ids[1]);
  assert.equal((await invoke(stdioClient, 'get', { run_id: ids[0] })).id, ids[0]);
  assert.equal(stderr, ''); passed = true;
} catch { process.exitCode = 1; }
finally {
  const results = await Promise.allSettled([httpClient?.close(), stdioClient?.close()]);
  if (results.some(r => r.status === 'rejected')) { passed = false; stage = 'cleanup'; }
  if (server) { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)); }
}
if (passed) process.stdout.write(JSON.stringify({ engineering: true, transports: ['streamable-http', 'stdio'], successful_tools_per_client: 3, explicit_scopes_per_client: 3, shared_snapshot_cross_read: true, identities_created: 0, provider_connected: false, desktop_clients_verified: false }) + '\n');
else { process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage, desktop_clients_verified: false }) + '\n'); process.exitCode = 1; }
