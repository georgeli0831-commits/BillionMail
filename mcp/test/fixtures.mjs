import { createServer, request } from 'node:http';
import { once } from 'node:events';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';

export const TOKEN_A = 'synthetic-transport-client-a';
export const TOKEN_B = 'synthetic-transport-client-b';
export const TOOL = {
  name: 'arbitrary_fixture_tool', description: 'Synthetic protocol fixture, not a Go business tool.',
  inputSchema: { type: 'object', properties: { nested: { type: 'object', additionalProperties: true } }, additionalProperties: false },
  annotations: { readOnlyHint: true }, _meta: { fixture: true },
};

export function json(res, value, status = 200) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(value));
}

export async function backend(handler) {
  const records = [];
  const sockets = new Set();
  const server = createServer((req, res) => {
    void (async () => {
      const chunks = [];
      for await (const chunk of req) chunks.push(chunk);
      const raw = Buffer.concat(chunks).toString();
      const record = { method: req.method, path: req.url, authorization: req.headers.authorization, body: raw ? JSON.parse(raw) : undefined };
      records.push(record);
      if (handler && await handler(record, res, req)) return;
      if (![TOKEN_A, TOKEN_B].includes((req.headers.authorization ?? '').replace(/^Bearer /, ''))) {
        json(res, { error: { code: 'UNAUTHORIZED', message: 'private internal error must not escape' } }, 401); return;
      }
      if (req.url === '/api/okwhip/agent/v1/catalog' && req.method === 'GET') json(res, { tools: [TOOL] });
      else if (req.url === '/api/okwhip/agent/v1/call' && req.method === 'POST') {
        json(res, { result: { client: req.headers.authorization === `Bearer ${TOKEN_A}` ? 'A' : 'B', echo: record.body.arguments } });
      } else json(res, { error: { code: 'UNAVAILABLE' } }, 404);
    })().catch(() => { if (!res.headersSent) json(res, {}, 500); });
  });
  server.on('connection', socket => { sockets.add(socket); socket.on('close', () => sockets.delete(socket)); });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const origin = `http://127.0.0.1:${server.address().port}`;
  return { origin, records, server, close: async () => {
    for (const socket of sockets) socket.destroy();
    await new Promise(resolve => server.close(resolve));
  } };
}

export async function httpClient(server, token = TOKEN_A) {
  const client = new Client({ name: 'untrusted-clientInfo-is-not-identity', version: 'test' });
  const url = new URL(`http://127.0.0.1:${server.address().port}/api/okwhip/mcp`);
  const transport = new StreamableHTTPClientTransport(url, { requestInit: { headers: { Authorization: `Bearer ${token}` }, redirect: 'error' } });
  try { await client.connect(transport); }
  catch (error) { await client.close(); throw error; }
  return client;
}

export async function closeHttp(server) {
  server.closeAllConnections();
  await new Promise(resolve => server.close(resolve));
}

export function rawRequest(server, { path = '/api/okwhip/mcp', method = 'POST', headers = {}, body = '{}' } = {}) {
  return new Promise((resolve, reject) => {
    const req = request({ hostname: '127.0.0.1', port: server.address().port, path, method, headers }, res => {
      const chunks = [];
      res.on('data', chunk => chunks.push(chunk));
      res.on('end', () => resolve({ status: res.statusCode, body: Buffer.concat(chunks).toString(), headers: res.headers }));
    });
    req.on('error', reject);
    req.end(body);
  });
}

export async function eventually(predicate, timeout = 1500) {
  const until = Date.now() + timeout;
  while (Date.now() < until) {
    if (predicate()) return;
    await new Promise(resolve => setTimeout(resolve, 5));
  }
  throw new Error('Synthetic event did not occur before deadline.');
}
