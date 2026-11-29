import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { CoreClient } from './core-client.js';
import { createProtocol } from './protocol.js';

try {
  const core = new CoreClient(process.env.BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN);
  // The owner supplies this variable in the client's configuration. Never save,
  // print or share it; each business request forwards its current value to Go.
  const protocol = createProtocol(core, () => {
    const token = process.env.BILLIONMAIL_OKWHIP_MCP_TOKEN;
    return token === undefined ? '' : `Bearer ${token}`;
  });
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
