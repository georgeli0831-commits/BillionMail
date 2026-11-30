import { Server } from '@modelcontextprotocol/sdk/server/index.js';
import {
  CallToolRequestSchema, ErrorCode, ListToolsRequestSchema, McpError,
  type CallToolResult,
} from '@modelcontextprotocol/sdk/types.js';
import { CoreError, type AgentClient } from './core-client.js';

export type Authorization = () => string;

function failure(error: unknown): { safe_code: string; message: string } {
  return {
    safe_code: error instanceof CoreError ? error.code : 'UNAVAILABLE',
    message: 'The backend request could not be completed.',
  };
}

export function createProtocol(core: AgentClient, authorization: Authorization): Server {
  // Each HTTP request gets a fresh instance. Stdio has one process/client.
  const server = new Server({ name: 'billionmail-mcp', version: '0.1.0' }, {
    capabilities: { tools: {} },
  });
  server.setRequestHandler(ListToolsRequestSchema, async (_request, extra) => {
    try { return await core.catalog(authorization(), extra.signal); }
    catch (error) {
      throw new McpError(ErrorCode.InternalError, 'Tool catalog unavailable.', failure(error));
    }
  });
  server.setRequestHandler(CallToolRequestSchema, async (request, extra): Promise<CallToolResult> => {
    try {
      const result = await core.call(authorization(), request.params.name, request.params.arguments ?? {}, extra.signal);
      const content: CallToolResult['content'] = [{ type: 'text', text: JSON.stringify(result) }];
      if (result !== null && typeof result === 'object' && !Array.isArray(result)) {
        return { content, structuredContent: result as Record<string, unknown> };
      }
      return { content };
    } catch (error) {
      return { isError: true, content: [{ type: 'text', text: JSON.stringify(failure(error)) }] };
    }
  });
  return server;
}
