// Synthetic SDK engineering clients against the real Go service and leased PG.
// Successful execution does not verify either desktop client's MCP integration.
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StdioClientTransport } from '@modelcontextprotocol/sdk/client/stdio.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { CoreClient } from '../dist/core-client.js';
import { startHttp } from '../dist/http.js';

const names = ['sourcing_ai_start', 'sourcing_ai_get', 'sourcing_ai_result',
  'sourcing_ai_cancel', 'sourcing_ai_metadata'];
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
  const args = JSON.parse(process.env.U5_ACTUAL_ARGS);
  assert.ok(origin && tokenHTTP && tokenStdio && tokenHTTP !== tokenStdio);
  server = await startHttp(new CoreClient(origin), 0);
  httpClient = new Client({ name: 'synthetic-ai-http', version: 'engineering' });
  await httpClient.connect(new StreamableHTTPClientTransport(
    new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`),
    { requestInit: { headers: { Authorization: `Bearer ${tokenHTTP}` }, redirect: 'error' } },
  ));
  stdioClient = new Client({ name: 'synthetic-ai-stdio', version: 'engineering' });
  const transport = new StdioClientTransport({
    command: process.execPath,
    args: [fileURLToPath(new URL('../dist/stdio-main.js', import.meta.url))],
    env: { BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN: origin, BILLIONMAIL_OKWHIP_MCP_TOKEN: tokenStdio },
    stderr: 'pipe',
  });
  transport.stderr.on('data', chunk => { stderr += chunk; });
  await stdioClient.connect(transport);
  stage = 'catalog';
  for (const client of [httpClient, stdioClient]) {
    const { tools } = await client.listTools();
    assert.equal(tools.filter(tool => tool.name.startsWith('sourcing_ai_')).length, 5);
    for (const name of names) {
      const tool = tools.find(tool => tool.name === name);
      assert.ok(tool);
      assert.equal(tool.inputSchema.additionalProperties, false);
      assert.equal(tool.annotations.openWorldHint, name === 'sourcing_ai_start');
    }
  }
  stage = 'screen';
  const httpArgs = { ...args, idempotency_key: 'sdk-ai-http-screen' };
  const first = await invoke(httpClient, names[0], httpArgs);
  const second = await invoke(stdioClient, names[0], { ...args, idempotency_key: 'sdk-ai-stdio-screen' });
  assert.notEqual(first.id, second.id);
  assert.equal(first.execution_mode, 'rules_only');
  assert.equal(second.execution_mode, 'rules_only');
  assert.equal(first.status, 'queued');
  assert.deepEqual(await invoke(httpClient, names[0], httpArgs), first);
  stage = 'client-isolation-and-local-tools';
  for (const [client, run, other] of [[httpClient, first, second], [stdioClient, second, first]]) {
    assert.equal((await invoke(client, names[1], { run_id: run.id })).id, run.id);
    const result = await invoke(client, names[2], { run_id: run.id });
    assert.equal(result.run.id, run.id);
    assert.deepEqual(result.companies, []);
    await invoke(client, names[1], { run_id: other.id }, 'INVALID_ARGUMENT');
    const metadata = await invoke(client, names[4], {});
    assert.equal(metadata.status, 'not_configured');
    assert.equal(metadata.configured, false);
    const missing = { input: { ...args.input, mode: 'research',
      supplier_name: 'synthetic-missing', model_id: 'missing-model' },
    idempotency_key: client === httpClient ? 'sdk-ai-no-model-http' : 'sdk-ai-no-model-stdio' };
    await invoke(client, names[0], missing, 'NOT_CONFIGURED');
    const cancelled = await invoke(client, names[3], { run_id: run.id, version: run.version,
      idempotency_key: client === httpClient ? 'sdk-ai-cancel-http' : 'sdk-ai-cancel-stdio' });
    assert.equal(cancelled.status, 'cancelled');
    assert.equal((await invoke(client, names[1], { run_id: run.id })).status, 'cancelled');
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
    successful_ai_tools_per_client: 5, other_client_rejected: true, missing_model_no_queue: true,
    idempotent_retry: true, queued_cancel: true, desktop_clients_verified: false }) + '\n');
} else {
  process.stderr.write(JSON.stringify({ engineering: true, status: 'failed', stage,
    desktop_clients_verified: false }) + '\n');
  process.exitCode = 1;
}
