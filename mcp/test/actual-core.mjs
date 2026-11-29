// Standalone engineering test. The Go test owns its disposable PG schema/tokens.
// This is not a Claude Desktop or Codex Desktop client-verification receipt.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';

const expectedTools = ['get_api_overview_stats', 'get_task_overview',
  'get_task_send_count_summary', 'suppression_add', 'suppression_check'];
const times = { start_time: 100, end_time: 200 };
const httpEmail = 'http-client@engineering.synthetic.invalid';
const stdioEmail = 'stdio-client@engineering.synthetic.invalid';
const httpKey = 'actual-http-suppression-v1';
const stdioKey = 'actual-stdio-suppression-v1';
let stage = 'setup';
let server, httpClient, stdioClient;
let stderr = '';
let passed = false;

async function call(client, name, args) {
  const response = await client.callTool({ name, arguments: args });
  assert.notEqual(response.isError, true);
  const value = response.structuredContent ?? JSON.parse(response.content[0].text);
  assert.ok(value && typeof value === 'object' && !Array.isArray(value));
  return value;
}

async function refused(client, name, args, code) {
  const response = await client.callTool({ name, arguments: args });
  assert.equal(response.isError, true);
  assert.equal(JSON.parse(response.content[0].text).safe_code, code);
}

function entryIdentity(entry, client) {
  assert.ok(Number.isInteger(entry.id) && entry.id > 0);
  assert.equal(entry.source, `agent:${client}`);
  assert.equal(entry.created_by, `agent:${client}`);
}

async function stats(client) {
  const overview = await call(client, 'get_task_overview', times);
  assert.equal(overview.sends, 2);
  assert.equal(overview.delivered, 1);
  assert.equal(overview.bounced, 1);
  assert.equal(overview.opened, 1);
  assert.equal(overview.clicked, 1);
  const api = await call(client, 'get_api_overview_stats', times);
  assert.equal(api.total_send, 1);
  const count = await call(client, 'get_task_send_count_summary', { ...times, task_id: 7 });
  assert.equal(count.task_id, 7);
  assert.equal(count.total_sent, 1);
  assert.equal(count.suppressed_count, 1);
  assert.equal(Object.hasOwn(count, 'minute_details'), false);
}

try {
  assert.equal(process.versions.node.split('.')[0], '24');
  const origin = process.env.UM_ACTUAL_CORE_ORIGIN;
  const tokenHTTP = process.env.UM_ACTUAL_TOKEN_HTTP;
  const tokenStdio = process.env.UM_ACTUAL_TOKEN_STDIO;
  assert.ok(origin && tokenHTTP && tokenStdio && tokenHTTP !== tokenStdio);
  server = await startHttp(new CoreClient(origin), 0);
  httpClient = new Client({ name: 'untrusted-stdio-name-over-http', version: 'engineering' });
  const httpTransport = new StreamableHTTPClientTransport(
    new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`),
    { requestInit: { headers: { Authorization: `Bearer ${tokenHTTP}` }, redirect: 'error' } },
  );
  await httpClient.connect(httpTransport);
  stdioClient = new Client({ name: 'untrusted-http-name-over-stdio', version: 'engineering' });
  const stdioTransport = new StdioClientTransport({
    command: process.execPath,
    args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))],
    env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: origin, BILLIONMAIL_OKWHIP_MCP_TOKEN: tokenStdio },
    stderr: 'pipe',
  });
  stdioTransport.stderr.on('data', chunk => { stderr += chunk; });
  await stdioClient.connect(stdioTransport);

  stage = 'catalog';
  for (const client of [httpClient, stdioClient]) {
    const { tools } = await client.listTools();
    assert.deepEqual(tools.map(tool => tool.name).sort(), expectedTools);
    assert.ok(tools.every(tool => tool.inputSchema.additionalProperties === false));
  }
  stage = 'stats';
  await stats(httpClient);
  await stats(stdioClient);
  stage = 'check';
  assert.equal((await call(httpClient, 'suppression_check', { recipient: httpEmail })).suppressed, false);
  assert.equal((await call(stdioClient, 'suppression_check', { recipient: stdioEmail })).suppressed, false);
  stage = 'add';
  const httpInput = { kind: 'email', value: httpEmail, reason: 'Synthetic actual Go/PG HTTP test', idempotency_key: httpKey };
  const stdioInput = { kind: 'email', value: stdioEmail, reason: 'Synthetic actual Go/PG stdio test', idempotency_key: stdioKey };
  const addedHTTP = await call(httpClient, 'suppression_add', httpInput);
  const addedStdio = await call(stdioClient, 'suppression_add', stdioInput);
  entryIdentity(addedHTTP, 'engineering-http');
  entryIdentity(addedStdio, 'engineering-stdio');
  stage = 'cross-read';
  const fromStdio = await call(stdioClient, 'suppression_check', { recipient: httpEmail });
  const fromHTTP = await call(httpClient, 'suppression_check', { recipient: stdioEmail });
  assert.equal(fromStdio.suppressed, true);
  assert.equal(fromHTTP.suppressed, true);
  assert.equal(fromStdio.entry.id, addedHTTP.id);
  assert.equal(fromHTTP.entry.id, addedStdio.id);
  entryIdentity(fromStdio.entry, 'engineering-http');
  entryIdentity(fromHTTP.entry, 'engineering-stdio');
  stage = 'retry';
  assert.deepEqual(await call(httpClient, 'suppression_add', httpInput), addedHTTP);
  stage = 'refusals';
  await refused(httpClient, 'suppression_remove', { id: addedHTTP.id, confirm: true, idempotency_key: 'actual-remove-denied-v1' }, 'FORBIDDEN');
  await refused(stdioClient, 'suppression_add', { ...stdioInput, idempotency_key: 'actual-source-denied-v1', source: 'public' }, 'INVALID_ARGUMENT');
  await refused(httpClient, 'suppression_add', { ...httpInput, idempotency_key: 'actual-actor-denied-v1', actor: 'public' }, 'INVALID_ARGUMENT');
  assert.ok(!stderr.includes(tokenHTTP) && !stderr.includes(tokenStdio));
  assert.equal(stderr, '');
  passed = true;
} catch {
  // Never serialize an assertion, stack, token, backend response or input.
  process.exitCode = 1;
} finally {
  const closed = await Promise.allSettled([httpClient?.close(), stdioClient?.close()]);
  if (closed.some(result => result.status === 'rejected')) { passed = false; stage = 'cleanup'; }
  if (server) {
    try { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)); }
    catch { passed = false; stage = 'cleanup'; }
  }
}

if (passed) {
  process.stdout.write(JSON.stringify({ engineering: true, transports: ['streamable-http', 'stdio'],
    tools_per_client: 5, cross_read: true, idempotent_retry: true, desktop_clients_verified: false }) + '\n');
} else {
  process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage, desktop_clients_verified: false }) + '\n');
  process.exitCode = 1;
}
