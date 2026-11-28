import { CoreClient } from './core-client.js';
import { startHttp } from './http.js';

try {
  const rawPort = process.env.BILLIONMAIL_OKWHIP_MCP_HTTP_PORT ?? '18952';
  if (!/^[1-9][0-9]{0,4}$/.test(rawPort)) throw new Error('port');
  const server = await startHttp(new CoreClient(process.env.BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN), Number(rawPort));
  // Never print headers, tokens, tool input or response content.
  process.stderr.write('BillionMail MCP loopback HTTP transport started.\n');
  const stop = () => { server.close(); server.closeAllConnections(); };
  process.once('SIGINT', stop);
  process.once('SIGTERM', stop);
} catch {
  process.stderr.write('BillionMail MCP transport failed to start.\n');
  process.exitCode = 1;
}
