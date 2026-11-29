import { createServer, type IncomingMessage, type Server as HttpServer, type ServerResponse } from 'node:http';
import { StreamableHTTPServerTransport } from '@modelcontextprotocol/sdk/server/streamableHttp.js';
import { CoreClient, CoreError } from './core-client.js';
import { createProtocol } from './protocol.js';

const MCP_PATH = '/api/okwhip/mcp';
const BODY_LIMIT = 4 * 1024 * 1024 + 4096;

function headerCount(req: IncomingMessage, name: string): number {
  return req.rawHeaders.filter((value, index) => index % 2 === 0 && value.toLowerCase() === name).length;
}

function reply(res: ServerResponse, status: number, message: string, code?: string): void {
  res.writeHead(status, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' });
  res.end(JSON.stringify({ jsonrpc: '2.0', id: null, error: {
    code: -32000, message, ...(code === undefined ? {} : { data: { safe_code: code } }),
  } }));
}

async function body(req: IncomingMessage): Promise<unknown> {
  if (Number(req.headers['content-length']) > BODY_LIMIT) throw new RangeError('body');
  let size = 0;
  const parts: Buffer[] = [];
  for await (const chunk of req) {
    const part = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk as Uint8Array);
    size += part.length;
    if (size > BODY_LIMIT) throw new RangeError('body');
    parts.push(part);
  }
  return JSON.parse(Buffer.concat(parts).toString('utf8')) as unknown;
}

export async function startHttp(core: CoreClient, port = 18952): Promise<HttpServer> {
  if (!Number.isInteger(port) || port < 0 || port > 65535) throw new Error('Invalid MCP port.');
  let authority = '';
  const active = new Set<() => Promise<void>>();
  const server = createServer((req, res) => {
    void (async () => {
      // Validate both independently; no wildcard CORS or forwarded Host trust.
      if (headerCount(req, 'host') !== 1 || req.headers.host !== authority || (req.headers.origin !== undefined && req.headers.origin !== `http://${authority}`)) {
        reply(res, 403, 'Request origin refused.'); return;
      }
      if (req.url !== MCP_PATH) { reply(res, 404, 'Not found.'); return; }
      if (req.method !== 'POST') {
        res.setHeader('Allow', 'POST'); reply(res, 405, 'Method not allowed.'); return;
      }
      if (active.size >= 8) { reply(res, 503, 'Service unavailable.'); return; }
      if (headerCount(req, 'authorization') > 1) {
        reply(res, 400, 'Invalid request.'); return;
      }
      let parsed: unknown;
      try { parsed = await body(req); }
      catch (error) { if (!res.destroyed) reply(res, error instanceof RangeError ? 413 : 400, 'Invalid request body.'); return; }
      const authorization = req.headers.authorization ?? '';
      const abort = new AbortController();
      let closed = false;
      const protocol = createProtocol(core, () => authorization);
      const transport = new StreamableHTTPServerTransport({ enableJsonResponse: true });
      const close = async () => {
        if (closed) return;
        closed = true; abort.abort(); active.delete(close);
        await protocol.close().catch(() => undefined);
      };
      active.add(close);
      res.on('close', () => { void close(); });
      const deadline = setTimeout(() => { void close(); res.destroy(); }, 12000);
      deadline.unref();
      try {
        // Go makes the authorization decision even for initialize/notifications.
        // The catalog is discarded, not cached or used as a local permissions map.
        await core.catalog(authorization, abort.signal);
        await protocol.connect(transport);
        await transport.handleRequest(req, res, parsed);
      } catch (error) {
        const code = error instanceof CoreError ? error.code : 'UNAVAILABLE';
        const statuses: Record<string, number> = { UNAUTHORIZED: 401, FORBIDDEN: 403, INVALID_ARGUMENT: 400, CONFLICT: 409, RATE_LIMITED: 429 };
        if (!res.headersSent && !res.destroyed) reply(res, statuses[code] ?? 503, 'Backend request unavailable.', code);
      } finally {
        clearTimeout(deadline);
        if (res.writableEnded || res.destroyed) await close();
      }
    })().catch(() => { if (!res.headersSent && !res.destroyed) reply(res, 500, 'Request unavailable.'); });
  });
  server.requestTimeout = 15000;
  server.headersTimeout = 5000;
  server.keepAliveTimeout = 1000;
  server.maxConnections = 64;
  server.on('close', () => { for (const close of active) void close(); });
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(port, '127.0.0.1', () => {
      server.off('error', reject);
      const address = server.address();
      if (address === null || typeof address === 'string') { reject(new Error('Invalid listener.')); return; }
      authority = `127.0.0.1:${address.port}`;
      resolve();
    });
  });
  return server;
}
