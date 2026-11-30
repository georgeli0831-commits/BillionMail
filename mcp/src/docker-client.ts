import { spawn } from 'node:child_process';
import { mkdtempSync, realpathSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { ListToolsResultSchema, type ListToolsResult } from '@modelcontextprotocol/sdk/types.js';
import { CoreError, RESPONSE_LIMIT, REQUEST_LIMIT, safeCode, type AgentClient } from './core-client.js';
import { INSPECT_FORMAT, readDockerProfile, validateContainer, type DockerProfile } from './docker-profile.js';

export type DockerRunner = (profile: DockerProfile, args: string[], input: string, signal: AbortSignal, limit: number) => Promise<Buffer>;
const quote = (value: string) => '"' + value.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\r/g, '\\r').replace(/\n/g, '\\n').replace(/\t/g, '\\t') + '"';

// Fixed executable, fixed reviewed Unix endpoint and argv only. No shell,
// inherited Docker context, credential config, token argv or token environment.
export const runDocker: DockerRunner = async (profile, args, input, signal, limit) => {
  if (signal.aborted) throw new CoreError();
  const config = mkdtempSync(path.join(realpathSync(tmpdir()), 'billionmail-mcp-docker-'));
  try {
    return await new Promise<Buffer>((resolve, reject) => {
      const child = spawn('/usr/local/bin/docker', ['--config', config, '--host', profile.docker_host, ...args], {
        shell: false, env: { PATH: '/usr/local/bin:/usr/bin:/bin' }, stdio: ['pipe', 'pipe', 'pipe'],
      });
      let size = 0, errors = 0, settled = false;
      const parts: Buffer[] = [];
      let kill: NodeJS.Timeout | undefined;
      const refuse = () => {
        if (settled) return;
        settled = true; child.kill('SIGTERM');
        kill = setTimeout(() => child.kill('SIGKILL'), 250); kill.unref();
        reject(new CoreError());
      };
      signal.addEventListener('abort', refuse, { once: true });
      child.stdout.on('data', (chunk: Buffer) => { size += chunk.length; if (size > limit) refuse(); else parts.push(chunk); });
      child.stderr.on('data', (chunk: Buffer) => { errors += chunk.length; if (errors > 8192) refuse(); });
      child.on('error', refuse);
      child.stdin.on('error', refuse);
      child.on('close', code => {
        rmSync(config, { recursive: true, force: true });
        signal.removeEventListener('abort', refuse);
        if (kill) clearTimeout(kill);
        if (settled) return;
        settled = true;
        if (code === 0) resolve(Buffer.concat(parts)); else reject(new CoreError());
      });
      child.stdin.end(input);
      if (signal.aborted) refuse();
    });
  } catch {
    // The child cleans only its fresh private nonce directory at close.
    throw new CoreError();
  }
};

export class DockerCoreClient implements AgentClient {
  private readonly profile: DockerProfile;
  constructor(profileFile: string, private readonly runner: DockerRunner = runDocker, private readonly timeoutMs = 8000) {
    this.profile = readDockerProfile(profileFile);
    if (!Number.isInteger(timeoutMs) || timeoutMs < 1 || timeoutMs > 8000) throw new Error('Local bridge timeout refused.');
  }

  async catalog(authorization: string, signal?: AbortSignal): Promise<ListToolsResult> {
    const value = await this.perform('GET', '/api/okwhip/agent/v1/catalog', authorization, undefined, signal);
    const parsed = ListToolsResultSchema.safeParse(value);
    if (!parsed.success) throw new CoreError();
    return parsed.data;
  }

  async call(authorization: string, tool: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<unknown> {
    const value = await this.perform('POST', '/api/okwhip/agent/v1/call', authorization, { tool, arguments: args }, signal);
    if (value === null || typeof value !== 'object' || !Object.hasOwn(value, 'result')) throw new CoreError();
    return (value as Record<string, unknown>).result;
  }

  private async perform(method: 'GET' | 'POST', endpoint: string, authorization: string, body: unknown, signal?: AbortSignal): Promise<unknown> {
    const bounded = AbortSignal.any([AbortSignal.timeout(this.timeoutMs), ...(signal ? [signal] : [])]);
    try {
      if (bounded.aborted || authorization.length > 520 || !/^Bearer [A-Za-z0-9._~+/-]+={0,2}$/.test(authorization)) throw new CoreError('UNAUTHORIZED');
      const encoded = body === undefined ? undefined : JSON.stringify(body);
      if (encoded !== undefined && Buffer.byteLength(encoded) > REQUEST_LIMIT) throw new CoreError('INVALID_ARGUMENT');
      const inspected = await this.runner(this.profile, ['inspect', '--type', 'container', '--format', INSPECT_FORMAT, this.profile.core_id, this.profile.guard_id], '', bounded, 16384);
      const entries = inspected.toString('utf8').trim().split('\n').map(line => JSON.parse(line) as unknown);
      if (entries.length !== 2) throw new CoreError();
      validateContainer(entries[0], this.profile, 'core'); validateContainer(entries[1], this.profile, 'guard');
      for (const id of [this.profile.core_id, this.profile.guard_id]) {
        const namespace = await this.runner(this.profile, ['exec', id, '/bin/busybox', 'readlink', '/proc/self/ns/net'], '', bounded, 128);
        if (namespace.toString('utf8').trim() !== this.profile.net_namespace) throw new CoreError();
      }
      const config = [
        'silent', 'show-error', 'noproxy = "*"', 'max-time = 7', 'max-redirs = 0', 'max-filesize = ' + RESPONSE_LIMIT,
        'url = ' + quote('http://127.0.0.1:18951' + endpoint), 'request = ' + quote(method),
        'header = ' + quote('Authorization: ' + authorization), 'header = "Accept: application/json"',
        'write-out = "\\n%{http_code}"', ...(encoded === undefined ? [] : ['header = "Content-Type: application/json"', 'data-binary = ' + quote(encoded)]),
      ].join('\n') + '\n';
      const output = await this.runner(this.profile, ['exec', '-i', this.profile.core_id, '/usr/bin/curl', '--disable', '--config', '-'], config, bounded, RESPONSE_LIMIT + 4);
      if (bounded.aborted) throw new CoreError();
      const text = output.toString('utf8'), match = /\n([0-9]{3})$/.exec(text);
      if (!match) throw new CoreError();
      const value: unknown = JSON.parse(text.slice(0, match.index));
      if (match[1] !== '200') throw new CoreError(safeCode(value));
      return value;
    } catch (error) {
      throw error instanceof CoreError ? error : new CoreError();
    }
  }
}
