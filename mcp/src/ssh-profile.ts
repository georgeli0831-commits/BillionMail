import { constants, closeSync, fstatSync, lstatSync, openSync } from 'node:fs';
import { isIP } from 'node:net';
import path from 'node:path';
import { readPrivateFile } from './private-file.js';

export interface SSHProfile {
  version: 1;
  host: string;
  port: number;
  user: 'okwhip-mcp';
  client_id: 'claude-remote' | 'codex-remote' | 'claude-drafts' | 'codex-drafts' | 'claude-audit' | 'codex-audit' | 'claude-acquire' | 'codex-acquire' | 'claude-import' | 'codex-import';
  identity_file: string;
  known_hosts_file: string;
}

const keys = ['version', 'host', 'port', 'user', 'client_id', 'identity_file', 'known_hosts_file'];
const record = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);
const canonicalPath = (value: unknown): value is string => typeof value === 'string' && path.isAbsolute(value) &&
  path.resolve(value) === value && !/[\x00-\x20\x7f%"'\\]/.test(value);

// JSON.parse validates the document but silently overwrites duplicate keys.
// Scan only the outer envelope; nested business payload remains Go-owned.
export function parseSSHJSON(text: string): unknown {
  const value: unknown = JSON.parse(text);
  const keys = new Set<string>();
  let depth = 0, quoted = false, escaped = false, expectKey = false, start = 0;
  for (let index = 0; index < text.length; index++) {
    const char = text[index];
    if (quoted) {
      if (escaped) { escaped = false; continue; }
      if (char === '\\') { escaped = true; continue; }
      if (char === '"') {
        quoted = false;
        if (depth === 1 && expectKey) {
          const key: unknown = JSON.parse(text.slice(start, index + 1));
          if (typeof key !== 'string' || keys.has(key)) throw new Error('SSH JSON refused.');
          keys.add(key); expectKey = false;
        }
      }
    } else if (char === '"') { quoted = true; start = index; }
    else if (char === '{' || char === '[') { depth++; if (depth === 1) expectKey = true; }
    else if (char === '}' || char === ']') depth--;
    else if (char === ',' && depth === 1) expectKey = true;
  }
  return value;
}

export function sshProfile(value: unknown): SSHProfile {
  if (!record(value) || Object.keys(value).length !== keys.length || !keys.every(key => Object.hasOwn(value, key))) throw new Error('SSH bridge profile refused.');
  const host = value.host;
  const hostname = typeof host === 'string' && host.length <= 253 && host.includes('.') &&
    host.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)) && !/^[0-9.]+$/.test(host);
  if (value.version !== 1 || typeof host !== 'string' || (isIP(host) !== 4 && !hostname) ||
    typeof value.port !== 'number' || !Number.isInteger(value.port) || value.port < 1 || value.port > 65535 || value.user !== 'okwhip-mcp' ||
    !['claude-remote', 'codex-remote', 'claude-drafts', 'codex-drafts', 'claude-audit', 'codex-audit', 'claude-acquire', 'codex-acquire', 'claude-import', 'codex-import'].includes(value.client_id as string) ||
    !canonicalPath(value.identity_file) || !canonicalPath(value.known_hosts_file) || value.identity_file === value.known_hosts_file) {
    throw new Error('SSH bridge profile refused.');
  }
  const profile: SSHProfile = { version: 1, host, port: value.port, user: 'okwhip-mcp', client_id: value.client_id as SSHProfile['client_id'],
    identity_file: value.identity_file, known_hosts_file: value.known_hosts_file };
  return Object.freeze(profile);
}

// Check ownership and file identity without reading any private-key bytes.
export function validateSSHFiles(profile: SSHProfile): void {
  for (const file of [profile.identity_file, profile.known_hosts_file]) {
    let fd: number | undefined;
    try {
      if (!process.getuid || !constants.O_NOFOLLOW) throw new Error();
      let parent = file;
      while (true) {
        if (lstatSync(parent).isSymbolicLink()) throw new Error();
        const next = path.dirname(parent);
        if (next === parent) break;
        parent = next;
      }
      fd = openSync(file, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
      const info = fstatSync(fd);
      if (!info.isFile() || info.uid !== process.getuid() || (info.mode & 0o777) !== 0o600 || info.nlink !== 1 || info.size < 1 || info.size > 65536) throw new Error();
    } catch {
      throw new Error('SSH bridge files refused.');
    } finally {
      if (fd !== undefined) closeSync(fd);
    }
  }
}

export function readSSHProfile(file: string): SSHProfile {
  try {
    const profile = sshProfile(parseSSHJSON(new TextDecoder('utf-8', { fatal: true }).decode(readPrivateFile(file, 8192))));
    validateSSHFiles(profile);
    return profile;
  } catch { throw new Error('SSH bridge profile refused.'); }
}
