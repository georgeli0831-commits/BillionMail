// Official SDK -> stdio -> unchanged fixed Docker bridge -> real Go backend.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync, realpathSync, statSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';

const [sdkRoot, phase, profile, tokenDir] = process.argv.slice(2);
const names = ['sourcing_search_config_status', 'sourcing_search_preview'];
const clients = new Map();
const transports = [];
const secrets = ['synthetic-key-brave', 'synthetic-key-serper', 'enc:v1:'];
let stage = 'setup';
let stderr = '';
let passed = false;
const checks = {};

function scan(value) {
  const raw = typeof value === 'string' ? value : JSON.stringify(value);
  for (const secret of secrets) assert.ok(!raw.includes(secret), 'credential sentinel appeared');
  return raw;
}

function value(response) {
  scan(response);
  assert.notEqual(response.isError, true);
  return response.structuredContent ?? JSON.parse(response.content[0].text);
}

async function refused(client, tool, args, code) {
  const response = await client.callTool({ name: tool, arguments: args });
  scan(response);
  assert.equal(response.isError, true);
  assert.equal(JSON.parse(response.content[0].text).safe_code, code);
}

try {
  assert.equal(process.versions.node.split('.')[0], '24');
  assert.ok(['status', 'preview', 'revoked'].includes(phase));
  for (const file of [sdkRoot, profile, tokenDir]) assert.equal(realpathSync(file), file);
  const require = createRequire(path.join(sdkRoot, 'package.json'));
  const { Client } = require('@modelcontextprotocol/sdk/client/index.js');
  const { StdioClientTransport } = require('@modelcontextprotocol/sdk/client/stdio.js');
  async function connect(id) {
    const tokenFile = path.join(tokenDir, id + '.token');
    const mode = statSync(tokenFile);
    assert.equal(mode.mode & 0o777, 0o600);
    secrets.push(readFileSync(tokenFile, 'utf8').trim());
    const client = new Client({ name: 'synthetic-' + id, version: 'qa-not-desktop' });
    const transport = new StdioClientTransport({
      command: process.execPath, args: [path.join(sdkRoot, 'dist/stdio-main.js')],
      env: { BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: tokenFile,
        BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE: profile }, stderr: 'pipe',
    });
    transport.stderr.on('data', chunk => {
      stderr += chunk.toString('utf8');
      if (stderr.length > 8192) void client.close();
    });
    transports.push(transport);
    clients.set(id, client);
    await client.connect(transport);
    return client;
  }
  for (const id of ['codex-search', 'claude-search']) await connect(id);
  if (phase === 'status') {
    stage = 'two-tool-catalog-and-zero-network-status';
    for (const client of clients.values()) {
      const catalog = await client.listTools();
      scan(catalog);
      assert.deepEqual(catalog.tools.map(tool => tool.name).sort(), [...names].sort());
      assert.ok(catalog.tools.every(tool => tool.inputSchema.additionalProperties === false));
      const preview = catalog.tools.find(tool => tool.name === names[1]);
      assert.equal(preview.annotations.readOnlyHint, false);
      assert.equal(preview.annotations.idempotentHint, false);
      const status = value(await client.callTool({ name: names[0], arguments: {} }));
      assert.equal(status.provider_network_requests, 0);
      assert.equal(status.provider_account_balance, 'unknown');
      assert.equal(status.local_budget.daily_limit, 5);
      assert.equal(status.local_budget.reserved_attempts, 0);
      assert.equal(status.providers.length, 5);
      for (const provider of ['brave', 'serper']) {
        const config = status.providers.find(row => row.provider === provider);
        assert.equal(config.hasApiKey, true);
        assert.equal(config.enabled, true);
      }
      await refused(client, 'whatsapp_drafts_save', {}, 'FORBIDDEN');
    }
    const legacy = await connect('legacy-wa');
    const legacyCatalog = await legacy.listTools();
    assert.deepEqual(legacyCatalog.tools.map(tool => tool.name).sort(), ['whatsapp_drafts_save', 'whatsapp_metadata']);
    await refused(legacy, names[0], {}, 'FORBIDDEN');
    checks.two_tools_each = true;
    checks.legacy_wa_preserved_and_mutual_scope_refused = true;
    checks.status_has_zero_provider_requests = true;
  } else if (phase === 'preview') {
    stage = 'explicit-preview-and-repeat-refusal';
    for (const [id, provider] of [['codex-search', 'brave'], ['claude-search', 'serper']]) {
      const client = clients.get(id);
      const args = { provider, query: 'synthetic cream distributor', count: 2,
        country: 'US', search_lang: 'en', contact_channel: 'whatsapp',
        request_id: 'qa-mcp-' + id + '-preview-001', confirm: true };
      const result = value(await client.callTool({ name: names[1], arguments: args }));
      assert.equal(result.may_charge, true);
      assert.equal(result.automatic_retry, false);
      assert.equal(result.preview.provider, provider);
      assert.equal(result.preview.provider_status, 'completed');
      assert.equal(result.preview.ephemeral, true);
      assert.equal(result.preview.requests_used, 1);
      assert.equal(result.preview.results.length, 1);
      assert.equal(result.local_budget.reserved_attempts, 1);
      assert.equal(result.local_budget.remaining_attempts, 4);
      if (provider === 'serper') {
        const contacts = result.preview.results[0].contacts;
        assert.deepEqual(contacts.map(item => item.channel).sort(), ['email', 'whatsapp']);
        assert.ok(contacts.every(item => item.status === 'unverified_search_result' && item.sources.length));
        assert.equal(contacts.find(item => item.channel === 'whatsapp').value, 'https://wa.me/12025550100');
        checks.canonical_public_whatsapp_unverified = true;
      }
      checks[provider + '_result_sha256'] = createHash('sha256').update(JSON.stringify(result)).digest('hex');
      await refused(client, names[1], args, 'CONFLICT');
      await refused(client, 'whatsapp_drafts_save', {}, 'FORBIDDEN');
      const status = value(await client.callTool({ name: names[0], arguments: { provider } }));
      assert.equal(status.local_budget.reserved_attempts, 1);
    }
    checks.single_explicit_preview_per_client = true;
    checks.duplicate_request_refused = true;
  } else {
    stage = 'revoked-live-token-refused';
    for (const client of clients.values()) {
      let refusedCatalog = false;
      try { await client.listTools(); }
      catch (error) { refusedCatalog = error?.data?.safe_code === 'UNAUTHORIZED'; }
      assert.equal(refusedCatalog, true);
      await refused(client, names[0], {}, 'UNAUTHORIZED');
    }
    checks.revoked_catalog_and_calls_refused = true;
  }
  scan(stderr);
  assert.equal(stderr, '');
  passed = true;
} catch (error) {
  const code = error?.data?.safe_code;
  if (['UNAUTHORIZED', 'FORBIDDEN', 'INVALID_ARGUMENT', 'CONFLICT', 'RATE_LIMITED', 'UNAVAILABLE'].includes(code)) checks.failure_code = code;
  process.exitCode = 1;
} finally {
  const closed = await Promise.allSettled([...clients.values()].map(client => client.close()));
  if (closed.some(result => result.status === 'rejected')) passed = false;
}
process.stdout.write(JSON.stringify({ pass: passed, phase, stage,
  actual_sdk_stdio_docker_bridge: true, desktop_clients_verified: false,
  credential_sentinels_absent: passed, ...checks }) + '\n');
if (!passed) process.exitCode = 1;
