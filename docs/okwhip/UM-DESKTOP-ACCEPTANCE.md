# UM 真实桌面客户端的本机合成验收

本入口准备了真实 Go/JWT/RBAC/PostgreSQL 和 Node MCP 服务，供业主在原版中文
业主页面亲自签发临时凭据。准备入口、工程 SDK 测试通过或显示工具列表，都不代表
Codex 与 Claude 两个真实桌面客户端已验收。完整策略、候选客户、图文草稿、资源、
多语言和版本接管仍待 U3/U7 的真实业务服务与工具。

遵循 [UM-PLAN](UM-PLAN.md)、[UM-AUTH](UM-AUTH.md)、
[UM-TRANSPORT](UM-TRANSPORT.md) 和 [UM-UI](UM-UI.md)。Claude 技术合同 133
要求实际客户端凭据由业主在 UI 签发并自行填入配置。助手不代写实际客户端配置，
不把凭据发给 Claude，不通过聊天、截图、日志或证据文件传播凭据。

## 服务与隔离范围

| 本机入口 | 作用 |
| --- | --- |
| `http://127.0.0.1:4360/outreach/mcp` | 原中文 UI、醒目标识“本机合成验收” |
| `http://127.0.0.1:18951` | 真实 Go MCP agent；每次验证当前数据库身份和作用域 |
| `http://127.0.0.1:18952/api/okwhip/mcp` | Codex 使用的 Streamable HTTP MCP |
| `mcp/dist/stdio-main.js` | Claude Desktop 自己启动的 stdio MCP；连接同一 Go agent |

手工 Go 测试复用原 RBAC、agent 和 suppression schema，并读取工程集成测试相同的
合成 task 7 数据。所有表都在新建的一次性 PG schema；初始 MCP token 列表为空。
不读取或修改现有 schema，不启动应用 entrypoint、SMTP、Docker、定时器、发送
controller 或其他业务后台任务。

Go 业主 HTTP API 绑定随机本机端口，使用真实 JWT middleware、当前 active admin
数据库角色和原 RBAC middleware。Python helper 仅转发精确的 owner 路由：
`GET /api/okwhip/v1/mcp/clients`、`POST /api/okwhip/v1/mcp/issue`、
`POST /api/okwhip/v1/mcp/revoke`。原始 Authorization 和原始 JSON body 直接透传；
缺失或错误的 Authorization 不会替换为管理员会话。不转发 Cookie、重定向、调用方
URL、查询参数或其他路径。body 上限 4096 bytes，后端超时 10 秒。

其余导航只读取已有静态合成 fixture；合成登录/退出会话是本地 UI 例外，其他
mutation 返回 405。精确的 `POST /api/logout` 只接受无查询参数的空对象，返回合成
成功让原版 UI 清除本机会话；不转发 Go、不修改数据库，也不更换认证头。
fixture 的历史统计
行仅是固定合成数据，服务没有发送能力。只有 `preview` / `synthetic-preview` 可登录
这个临时 UI；获得的合成 admin JWT 仅用于此隔离 schema 的 UI 会话，不能作为 Node
或 MCP 的特权凭据。该会话通过 0600 私密 manifest 传给 helper，值不会进入 argv、
环境变量、stdout 或公共证据；进程结束时删除 manifest 和临时 schema。

## 先准备，再启动

整合者先确认完整回归、原镜像和独立审查已完成，并持有共享 PG fixture lease。
该 lease 必须一直保留到手工测试退出和 schema 清理完成；不要与其他 PG fixture
测试并行。此文档不代替取得 lease，也不自动启动数据库。

PG fixture 固定为 `127.0.0.1:25439`、数据库/用户 `bm1_fixture`，密码是工程测试中
现有的 `synthetic-bm1-local-only`。此账号仅访问本机合成 fixture。确认 4360 的旧
预览已停止，18951、18952 可用；不要终止不属于本任务的进程。

需要已构建的 `core/frontend/dist-local-preview/index.html`、`mcp/dist/http-main.js`
和 `mcp/dist/stdio-main.js`。使用已安装的 Node 24 和锁文件构建；不改生产 build
配置或现有客户端配置。本机 Node 24 路径先用 `--version` 核对。

整合者在持有全局 lease 的终端运行，保持终端和服务存活：

```sh
cd /Users/lijiaming/Projects/N2O-气体/artifacts/worktrees/billionmail-um/core
UM_DESKTOP_ACCEPTANCE=true \
UM_TEST_POSTGRES=true \
UM_NODE_BINARY=/opt/homebrew/opt/node@24/bin/node \
UM_ACCEPTANCE_ARTIFACT_DIR=/private/tmp/um-desktop-acceptance \
GOCACHE=/private/tmp/um-desktop-go-cache \
go test ./internal/controller/okwhip_agent \
  -run '^TestUMDesktopAcceptance$' -count=1 -v -timeout=4h15m
```

默认未设 `UM_DESKTOP_ACCEPTANCE=true` 时只 skip；不占端口或 PG lease。此测试本身
不获取 lease；调用者负责。最长运行四小时。若上次留下
`stop-desktop-acceptance`，应先确认旧进程已退出，再移除旧 sentinel 后重启。

准备完成只输出固定 ready 消息和本机页面 URL。父进程会先检查带合成标记的 UI
HTML、无 bearer 的 Go agent 返回 401、无认证的 Node HTTP 返回 401，以及子进程
仍运行；不通过含密钥请求来伪造 readiness。

## 业主最后手工连接两端

1. 打开本机 UI，用上述合成账号登录，进入“客户开发 → MCP 接入”。若旧预览会话
   仍留在该 origin 的浏览器中，先使用页头“退出登录”并确认，然后重新登录。不要截图
   浏览器存储、网络响应或凭据弹窗。初始列表必须为空。
2. 手动签发 `codex-desktop`，勾选全部五项 scope、有效期和确认框。只在首次成功
   弹窗中自行复制凭据到 Codex 本机配置；关闭后无法恢复。若丢失，手工撤销后重签。
3. 同样手动签发 `claude-desktop`，仅填入 Claude 的本机配置。两端使用各自 token，
   不交换 token。助手不能点击签发、读取弹窗或收集 clipboard。
4. 由业主自行保存并重新加载应用；旧聊天可能需要新聊天才能取得新工具目录。
   先核对已配置的 server 出现五项工具，再进行下面的实际调用；仅出现目录不算通过。
   所有本机服务必须持续运行。此阶段未自动重启任何应用。

Codex 的 HTTP 配置模板（只有占位符，业主自行填入真实值；保留已有配置）：

```toml
[mcp_servers.okwhip_um]
url = "http://127.0.0.1:18952/api/okwhip/mcp"
http_headers = { Authorization = "Bearer <OWNER_ENTERED_CODEX_DESKTOP_TOKEN>" }
enabled_tools = ["suppression_check", "suppression_add", "get_task_overview", "get_api_overview_stats", "get_task_send_count_summary"]
startup_timeout_sec = 20
tool_timeout_sec = 30
```

也可由业主使用官方支持的 `bearer_token_env_var`，但启动桌面应用的实际环境必须能
读到该值。不要把从终端设置环境变量就当作 GUI 已收到它，也不要用生成另一工程
client 或另开 app-server 的结果代替本来要验收的 Codex 桌面应用。

Claude Desktop 的本地 stdio 配置模板（合入现有 `mcpServers`，不覆盖其他 server）：

```json
{
  "mcpServers": {
    "okwhip_um": {
      "command": "/opt/homebrew/opt/node@24/bin/node",
      "args": [
        "/Users/lijiaming/Projects/N2O-气体/artifacts/worktrees/billionmail-um/mcp/dist/stdio-main.js"
      ],
      "env": {
        "BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN": "http://127.0.0.1:18951",
        "BILLIONMAIL_OKWHIP_MCP_TOKEN": "<OWNER_ENTERED_CLAUDE_DESKTOP_TOKEN>"
      }
    }
  }
}
```

上述实际配置含秘密，仅由业主在本机编辑；不要提交或回传。Claude 通过绝对 Node24
路径启动已有 stdio entrypoint，不使用 Python preview 或任何管理员 JWT。

配置语法来源核对于 2026-11-29：[OpenAI 官方 MCP 配置说明](https://developers.openai.com/codex/mcp/)
说明 HTTP URL、headers、环境变量和工具限制；[MCP 官方本地服务器指南](https://modelcontextprotocol.io/docs/develop/connect-local-servers)
说明 Claude Desktop 的 `mcpServers`、绝对路径和配置后重新启动。具体桌面版本的
界面可能不同，以其设置页为准，助手不会替业主改变配置或重启应用。

## 实际双端验收

仅允许以下五个工具，不提供发送、排程、移出、导入、客户列表、原始日志、设置或
业主 token 管理工具。scope 来自 Go，不能靠 `Server.clientInfo` 或 prompt 宣称身份。

每个真实桌面客户端都必须实际调用：

| 工具 | 本次合成参数 |
| --- | --- |
| `suppression_check` | 检查自己的合成邮箱，添加前应未禁止 |
| `suppression_add` | `kind=email`、自己的合成邮箱、明确合成原因、唯一幂等键 |
| `get_task_overview` | `start_time=1`、`end_time=1000` |
| `get_api_overview_stats` | `start_time=1`、`end_time=1000` |
| `get_task_send_count_summary` | `task_id=7`、`start_time=1`、`end_time=1000` |

Codex 使用 `codex-desktop-proof@example.invalid`，幂等键
`desktop-codex-proof-20261129`；Claude 使用 `claude-desktop-proof@example.invalid`，
幂等键 `desktop-claude-proof-20261129`。若重做完整新实验，换新的邮箱和幂等键。
`get_task_send_count_summary` 应读到 task 7 的 `total_sent=1`、
`suppressed_count=1`，无收件人或 minute_details。其余统计来自同一合成 task/API
fixture；不把历史记录解释为实际投递。

之后 Codex 用 `suppression_check` 读回 Claude 的邮箱，Claude 读回 Codex 的邮箱，
都必须看到 suppressed=true，来源分别为 `agent:claude-desktop` 和
`agent:codex-desktop`。再次使用自己的相同幂等键重试添加，不应新增规则或改变首次
来源。实际返回和审计必须核对，不能以工程 client 的名字或 MCP 初始化 clientInfo
替代 token 确认的身份。

整合者最后在仍存活的隔离 fixture 内只读核验：两 client 各五工具的成功调用记录、
两条规则的 Go 派生来源/actor、两次交叉检查的真实客户端工具结果、幂等重试、无
发送 controller。可记录工具名、计数、状态和合成规则摘要；不记录 bearer/JWT、
verifier、完整请求/响应或配置文件。若任一客户端等待加载或失败，仍写“待验收”。

`desktop-public-status.json` 只有计数和服务状态，并始终明确
`desktop_clients_verified=false`。它不自动推断真实客户端身份或验收通过；实际双端
证据应由整合者另行记录。SDK、curl、HTTP/UI 检查和本入口 smoke 都不能替代本节。

## 结束与清理

业主可先在 UI 手动撤销两 token，并自行移除或停用两客户端条目。随后整合者创建
`UM_ACCEPTANCE_ARTIFACT_DIR/stop-desktop-acceptance`，或正常发送 SIGINT/SIGTERM。
测试会终止 Python/Node 子进程、关闭 Go agent/owner server、删除私密 manifest、
关闭 DB 并 DROP 临时 schema；超时四小时也走同一清理路径。强制 SIGKILL 或系统
崩溃无法执行进程清理，应先只读核对遗留进程/临时 schema，再由整合者按原 fixture
规则清理。不要让 lease 提前释放，不要让长期运行的服务失去其 schema。
