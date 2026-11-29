// Synthetic engineering clients against the real Go service and disposable PG.
// This does not claim either desktop application's MCP integration was loaded.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';

const names = ['sourcing_search_start', 'sourcing_search_get', 'sourcing_search_results',
  'sourcing_search_provider_status', 'sourcing_search_discover', 'sourcing_search_discovery_get'];
let stage = 'setup';
let server, httpClient, stdioClient;
let stderr = '';
let passed = false;

async function invoke(client, name, args, expectedError) {
  const response = await client.callTool({ name, arguments: args });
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
  const tokenHTTP = process.env.UM_ACTUAL_TOKEN_HTTP;
  const tokenStdio = process.env.UM_ACTUAL_TOKEN_STDIO;
  const strategy = JSON.parse(process.env.U3_ACTUAL_STRATEGY);
  assert.ok(origin && tokenHTTP && tokenStdio && tokenHTTP !== tokenStdio);
  server = await startHttp(new CoreClient(origin), 0);
  httpClient = new Client({ name: 'synthetic-search-http', version: 'engineering' });
  await httpClient.connect(new StreamableHTTPClientTransport(
    new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`),
    { requestInit: { headers: { Authorization: `Bearer ${tokenHTTP}` }, redirect: 'error' } },
  ));
  stdioClient = new Client({ name: 'synthetic-search-stdio', version: 'engineering' });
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
    for (const name of names) {
      const tool = tools.find(tool => tool.name === name);
      assert.ok(tool);
      assert.equal(tool.inputSchema.additionalProperties, false);
      assert.equal(tool.annotations.openWorldHint, name === 'sourcing_search_discover');
    }
  }
  stage = 'search';
  const args = { strategy_id: strategy.id, strategy_version: strategy.version,
    filters: strategy.config.filters, limit: 1 };
  const httpArgs = { ...args, idempotency_key: 'sdk-http-search-intent' };
  const first = await invoke(httpClient, names[0], httpArgs);
  const second = await invoke(stdioClient, names[0], { ...args, idempotency_key: 'sdk-stdio-search-intent' });
  assert.equal(first.total, 2);
  assert.equal(second.total, 2);
  assert.equal(first.hits.length, 1);
  assert.equal(second.hits.length, 1);
  assert.notEqual(first.run.id, second.run.id);
  stage = 'cross-read';
  assert.equal((await invoke(stdioClient, names[1], { run_id: first.run.id })).id, first.run.id);
  assert.equal((await invoke(httpClient, names[1], { run_id: second.run.id })).id, second.run.id);
  for (const [client, run] of [[httpClient, first], [stdioClient, second]]) {
    const page = await invoke(client, names[2], { run_id: run.run.id, cursor: run.next_cursor, limit: 1 });
    assert.equal(page.hits.length, 1);
    assert.equal(page.next_cursor, '');
    assert.equal((await invoke(client, names[3], {})).status, 'not_configured');
  }
  stage = 'retry-and-refusals';
  assert.deepEqual(await invoke(httpClient, names[0], httpArgs), first);
  const discovery = { input: { ...args, query: 'synthetic foodservice', count: 1, offset: 0,
    search_lang: 'en', ui_lang: 'en-US' }, idempotency_key: 'sdk-no-provider-search' };
  delete discovery.input.limit;
  for (const client of [httpClient, stdioClient]) {
    await invoke(client, names[4], discovery, 'NOT_CONFIGURED');
    await invoke(client, names[5], { run_id: '0'.repeat(32) }, 'NOT_CONFIGURED');
    await invoke(client, names[2], { run_id: first.run.id, cursor: first.next_cursor + 'x', limit: 1 }, 'INVALID_ARGUMENT');
  }
  assert.equal(stderr, '');
  passed = true;
} catch {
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
    successful_local_tools_per_client: 4, discovery_refusal_tools_per_client: 2,
    cross_read: true, idempotent_retry: true, desktop_clients_verified: false }) + '\n');
} else {
  process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage,
    desktop_clients_verified: false }) + '\n');
  process.exitCode = 1;
}
