import { spawn } from 'node:child_process';
import { ListToolsResultSchema, type ListToolsResult } from '@modelcontextprotocol/sdk/types.js';
import { CoreError, RESPONSE_LIMIT, safeCode, type AgentClient } from './core-client.js';
import { parseSSHJSON, readSSHProfile, validateSSHFiles, type SSHProfile } from './ssh-profile.js';

export const SSH_COMMAND = 'okwhip-mcp-v1';
export const SSH_ARGUMENT_LIMIT = 64 * 1024;
export const SSH_REQUEST_LIMIT = 80 * 1024;
export const SSH_RESPONSE_LIMIT = RESPONSE_LIMIT + 64;
export type SSHRunner = (profile: SSHProfile, input: string, signal: AbortSignal, limit: number) => Promise<Buffer>;
const record = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);

// The dedicated server account's ForceCommand owns the actual relay and target.
// No request can supply SSH options, a remote command, URL or Docker arguments.
export function sshArgs(profile: SSHProfile): string[] {
  return [
    '-F', '/dev/null', '-T', '-a', '-x', '-p', String(profile.port), '-l', profile.user, '-i', profile.identity_file,
    '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes', '-o', 'IdentityAgent=none',
    '-o', 'PreferredAuthentications=publickey', '-o', 'PubkeyAuthentication=yes',
    '-o', 'PasswordAuthentication=no', '-o', 'KbdInteractiveAuthentication=no', '-o', 'NumberOfPasswordPrompts=0',
    '-o', 'StrictHostKeyChecking=yes', '-o', 'UserKnownHostsFile=' + profile.known_hosts_file,
    '-o', 'GlobalKnownHostsFile=/dev/null', '-o', 'UpdateHostKeys=no', '-o', 'VerifyHostKeyDNS=no',
    '-o', 'CheckHostIP=yes', '-o', 'ProxyCommand=none', '-o', 'ProxyJump=none',
    '-o', 'ForwardAgent=no', '-o', 'ClearAllForwardings=yes', '-o', 'ExitOnForwardFailure=yes',
    '-o', 'PermitLocalCommand=no', '-o', 'ControlMaster=no', '-o', 'ControlPath=none', '-o', 'ControlPersist=no',
    '-o', 'ConnectionAttempts=1', '-o', 'ConnectTimeout=3', '-o', 'ServerAliveInterval=2', '-o', 'ServerAliveCountMax=2',
    '--', profile.host, SSH_COMMAND,
  ];
}

// Only the subprocess boundary is injectable for unit tests. Production always
// executes /usr/bin/ssh with a minimal environment and a fixed command marker.
export function createSSHRunner(spawnProcess: typeof spawn = spawn): SSHRunner {
  return async (profile, input, signal, limit) => {
    if (signal.aborted || Buffer.byteLength(input) > SSH_REQUEST_LIMIT) throw new CoreError();
    validateSSHFiles(profile);
    return new Promise<Buffer>((resolve, reject) => {
      const child = spawnProcess('/usr/bin/ssh', sshArgs(profile), {
        shell: false, env: { PATH: '/usr/bin:/bin', LANG: 'C' }, stdio: ['pipe', 'pipe', 'pipe'],
      });
      let size = 0, errors = 0, settled = false;
      const parts: Buffer[] = [];
      let kill: NodeJS.Timeout | undefined;
      const refuse = () => {
        if (settled) return;
        settled = true;
        child.kill('SIGTERM');
        kill = setTimeout(() => child.kill('SIGKILL'), 250); kill.unref();
        reject(new CoreError());
      };
      signal.addEventListener('abort', refuse, { once: true });
      child.stdout.on('data', (chunk: Buffer) => { size += chunk.length; if (size > limit) refuse(); else parts.push(chunk); });
      child.stderr.on('data', (chunk: Buffer) => { errors += chunk.length; if (errors > 8192) refuse(); });
      child.on('error', refuse);
      child.stdin.on('error', refuse);
      child.stdout.on('error', refuse);
      child.stderr.on('error', refuse);
      child.on('close', code => {
        signal.removeEventListener('abort', refuse);
        if (kill) clearTimeout(kill);
        if (settled) return;
        settled = true;
        if (code === 0) resolve(Buffer.concat(parts)); else reject(new CoreError(code === 64 ? 'INVALID_ARGUMENT' : 'UNAVAILABLE'));
      });
      try { child.stdin.end(input); } catch { refuse(); }
      if (signal.aborted) refuse();
    });
  };
}

export const runSSH = createSSHRunner();

export class SSHCoreClient implements AgentClient {
  private readonly profile: SSHProfile;
  constructor(profileFile: string, private readonly runner: SSHRunner = runSSH, private readonly timeoutMs = 8000) {
    this.profile = readSSHProfile(profileFile);
    if (!Number.isInteger(timeoutMs) || timeoutMs < 1 || timeoutMs > 8000) throw new Error('SSH bridge timeout refused.');
  }

  async catalog(authorization: string, signal?: AbortSignal): Promise<ListToolsResult> {
    const value = await this.perform('catalog', authorization, undefined, undefined, signal);
    const parsed = ListToolsResultSchema.safeParse(value);
    if (!parsed.success) throw new CoreError();
    return parsed.data;
  }

  async call(authorization: string, tool: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<unknown> {
    const value = await this.perform('call', authorization, tool, args, signal);
    if (!record(value) || Object.keys(value).length !== 1 || !Object.hasOwn(value, 'result')) throw new CoreError();
    return value.result;
  }

  private async perform(operation: 'catalog' | 'call', authorization: string, tool?: string, args?: Record<string, unknown>, signal?: AbortSignal): Promise<unknown> {
    const bounded = AbortSignal.any([AbortSignal.timeout(this.timeoutMs), ...(signal ? [signal] : [])]);
    try {
      if (bounded.aborted) throw new CoreError();
      if (!/^Bearer bmcp_[A-Za-z0-9_-]{43}$/.test(authorization)) throw new CoreError('UNAUTHORIZED');
      const envelope: Record<string, unknown> = { version: 1, operation, authorization };
      if (operation === 'call') {
        if (typeof tool !== 'string' || !/^[a-z][a-z0-9_]{0,63}$/.test(tool) || !record(args)) throw new CoreError('INVALID_ARGUMENT');
        let encoded: string | undefined;
        try { encoded = JSON.stringify(args); } catch { throw new CoreError('INVALID_ARGUMENT'); }
        if (encoded === undefined || Buffer.byteLength(encoded) > SSH_ARGUMENT_LIMIT) throw new CoreError('INVALID_ARGUMENT');
        const normalized: unknown = JSON.parse(encoded);
        if (!record(normalized)) throw new CoreError('INVALID_ARGUMENT');
        envelope.tool = tool;
        envelope.arguments = normalized;
      }
      const input = JSON.stringify(envelope) + '\n';
      if (Buffer.byteLength(input) > SSH_REQUEST_LIMIT) throw new CoreError('INVALID_ARGUMENT');
      const output = await this.runner(this.profile, input, bounded, SSH_RESPONSE_LIMIT);
      if (bounded.aborted || output.length > SSH_RESPONSE_LIMIT) throw new CoreError();
      const value = parseSSHJSON(new TextDecoder('utf-8', { fatal: true }).decode(output));
      if (!record(value) || Object.keys(value).length !== 3 || value.version !== 1 || !Object.hasOwn(value, 'body') ||
        !Number.isInteger(value.status) || (value.status as number) < 100 || (value.status as number) > 599) throw new CoreError();
      if (value.status !== 200) throw new CoreError(safeCode(value.body));
      return value.body;
    } catch (error) { throw error instanceof CoreError ? error : new CoreError(); }
  }
}
