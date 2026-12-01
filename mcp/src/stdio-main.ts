import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { CoreClient } from './core-client.js';
import { createProtocol } from './protocol.js';
import { authorizationFromEnvironment } from './authorization.js';
import { DockerCoreClient } from './docker-client.js';
import { SSHCoreClient } from './ssh-client.js';

try {
  const profile = process.env.BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE;
  const sshProfile = process.env.BILLIONMAIL_OKWHIP_MCP_SSH_PROFILE_FILE;
  const origin = process.env.BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN;
  if ([profile, sshProfile, origin].filter(value => value !== undefined).length > 1) throw new Error('Conflicting bridge sources.');
  if (sshProfile !== undefined && (process.env.BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE === undefined || process.env.BILLIONMAIL_OKWHIP_MCP_TOKEN !== undefined)) throw new Error('SSH credentials require a private token file.');
  const core = sshProfile !== undefined ? new SSHCoreClient(sshProfile) : profile !== undefined ? new DockerCoreClient(profile) : new CoreClient(origin);
  const protocol = createProtocol(core, authorizationFromEnvironment());
  const transport = new StdioServerTransport(process.stdin, process.stdout, { maxBufferSize: 4 * 1024 * 1024 + 4096 });
  let stopping = false;
  const stop = async () => {
    if (stopping) return;
    stopping = true;
    process.stdin.pause();
    await protocol.close().catch(() => undefined);
  };
  protocol.onerror = () => {
    process.stderr.write('BillionMail MCP input rejected.\n');
    process.exitCode = 1;
    void stop();
  };
  protocol.onclose = () => { void stop(); };
  process.stdin.on('end', () => { void stop(); });
  process.once('SIGINT', () => { void stop(); });
  process.once('SIGTERM', () => { void stop(); });
  await protocol.connect(transport);
} catch {
  process.stderr.write('BillionMail MCP transport failed to start.\n');
  process.exitCode = 1;
}
