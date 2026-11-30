import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { CoreClient } from './core-client.js';
import { createProtocol } from './protocol.js';
import { authorizationFromEnvironment } from './authorization.js';
import { DockerCoreClient } from './docker-client.js';

try {
  const profile = process.env.BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE;
  if (profile !== undefined && process.env.BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN !== undefined) throw new Error('Conflicting local bridge sources.');
  const core = profile === undefined ? new CoreClient(process.env.BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN) : new DockerCoreClient(profile);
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
