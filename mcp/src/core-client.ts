import { request } from 'node:http';
import { ListToolsResultSchema, type ListToolsResult } from '@modelcontextprotocol/sdk/types.js';

// A legal 50-strategy page or a 200-evidence company can exceed 1MiB.
// The Go service bounds each field and collection; 16MiB covers those maxima.
export const RESPONSE_LIMIT = 16 * 1024 * 1024;
export const REQUEST_LIMIT = 4 * 1024 * 1024 + 4096;
const SAFE_CODES = new Set([
  'UNAUTHORIZED', 'FORBIDDEN', 'INVALID_ARGUMENT', 'CONFLICT', 'RATE_LIMITED', 'UNAVAILABLE',
  'NOT_CONFIGURED', 'STORAGE_RIGHTS_REQUIRED', 'BUDGET_REACHED', 'CONTACT_BLOCKED',
]);

export class CoreError extends Error {
  constructor(readonly code = 'UNAVAILABLE') {
    super('The backend request could not be completed.');
  }
}

export interface AgentClient {
  catalog(authorization: string, signal?: AbortSignal): Promise<ListToolsResult>;
  call(authorization: string, tool: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<unknown>;
}

export function coreOrigin(value = 'http://127.0.0.1:18951'): URL {
  const match = /^http:\/\/127\.0\.0\.1:([1-9][0-9]{0,4})$/.exec(value);
  if (!match || Number(match[1]) > 65535) throw new Error('Invalid loopback core origin.');
  return new URL(value);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

export function safeCode(value: unknown): string {
  if (isRecord(value) && isRecord(value.error) && typeof value.error.code === 'string') {
    if (SAFE_CODES.has(value.error.code)) return value.error.code;
  }
  return 'UNAVAILABLE';
}

// No proxy environment, arbitrary target, redirects, token cache or response cache.
export class CoreClient implements AgentClient {
  private readonly origin: URL;

  constructor(origin?: string, private readonly timeoutMs = 8000) {
    this.origin = coreOrigin(origin);
    if (!Number.isInteger(timeoutMs) || timeoutMs < 1 || timeoutMs > 15000) {
      throw new Error('Invalid backend timeout.');
    }
  }

  async catalog(authorization: string, signal?: AbortSignal): Promise<ListToolsResult> {
    const value = await this.perform('GET', '/api/okwhip/agent/v1/catalog', authorization, undefined, signal);
    const parsed = ListToolsResultSchema.safeParse(value);
    if (!parsed.success) throw new CoreError();
    return parsed.data;
  }

  async call(authorization: string, tool: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<unknown> {
    const value = await this.perform('POST', '/api/okwhip/agent/v1/call', authorization, { tool, arguments: args }, signal);
    if (!isRecord(value) || !Object.hasOwn(value, 'result')) throw new CoreError();
    return value.result;
  }

  private async perform(method: 'GET' | 'POST', path: string, authorization: string, body?: unknown, signal?: AbortSignal): Promise<unknown> {
    let encoded: string | undefined;
    try { encoded = body === undefined ? undefined : JSON.stringify(body); }
    catch { throw new CoreError('INVALID_ARGUMENT'); }
    if (encoded !== undefined && Buffer.byteLength(encoded) > REQUEST_LIMIT) throw new CoreError('INVALID_ARGUMENT');
    const bounded = AbortSignal.any([AbortSignal.timeout(this.timeoutMs), ...(signal ? [signal] : [])]);
    return new Promise((resolve, reject) => {
      const req = request({
        hostname: '127.0.0.1', port: this.origin.port, path, method,
        agent: false, signal: bounded,
        headers: {
          Authorization: authorization, Accept: 'application/json',
          ...(encoded === undefined ? {} : {
            'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(encoded),
          }),
        },
      }, res => {
        let size = 0;
        const parts: Buffer[] = [];
        if (Number(res.headers['content-length']) > RESPONSE_LIMIT) {
          res.destroy(); reject(new CoreError()); return;
        }
        res.on('data', (chunk: Buffer) => {
          size += chunk.length;
          if (size > RESPONSE_LIMIT) { res.destroy(); reject(new CoreError()); }
          else parts.push(chunk);
        });
        res.on('end', () => {
          let value: unknown;
          try { value = JSON.parse(Buffer.concat(parts).toString('utf8')); }
          catch { reject(new CoreError()); return; }
          // A redirect is a refusal, never a second request with the bearer token.
          if (res.statusCode !== 200) { reject(new CoreError(safeCode(value))); return; }
          resolve(value);
        });
        res.on('error', () => reject(new CoreError()));
      });
      req.on('error', () => reject(new CoreError()));
      req.end(encoded);
    });
  }
}
