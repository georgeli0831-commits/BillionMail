import { readPrivateFile } from './private-file.js';
import type { Authorization } from './protocol.js';

function bearer(value: string): string {
  if (value.length < 1 || value.length > 512 || !/^[A-Za-z0-9._~+/-]+={0,2}$/.test(value)) throw new Error('Local credential refused.');
  return `Bearer ${value}`;
}

export function authorizationFromEnvironment(env: NodeJS.ProcessEnv = process.env): Authorization {
  const file = env.BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE;
  if (file !== undefined && env.BILLIONMAIL_OKWHIP_MCP_TOKEN !== undefined) throw new Error('Conflicting local credential sources.');
  const provider = file === undefined
    ? () => env.BILLIONMAIL_OKWHIP_MCP_TOKEN === undefined ? '' : bearer(env.BILLIONMAIL_OKWHIP_MCP_TOKEN)
    : () => bearer(readPrivateFile(file, 514).toString('utf8').replace(/\r?\n$/, ''));
  provider(); // Fail startup honestly; subsequent calls re-read a rotated file.
  return provider;
}
