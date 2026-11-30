# 真实 MCP 搜索链的隔离 QA

本脚本不自动启动，必须由根任务提供已审核固定 source commit 和本地已缓存的 immutable amd64 镜像。它只操作自己的 nonce 项目、状态、PG、网络和卷，不读取用户实例或真实 Key。测试成功也只表示官方 SDK 的 stdio/固定 Docker 桥已验，不表示 Codex Desktop 或 Claude Desktop 已加载连接。

运行依赖：Mac 本地 Unix Docker endpoint、已缓存四个基础镜像及新 core 镜像、Node 24 `/opt/homebrew/opt/node@24/bin/node`、本工作树 `mcp/dist` 与已安装的 SDK 依赖、OpenSSL。不得 pull、安装服务、发布公网端口、改 guard 或挂 Docker socket 入容器。桥使用原源码固定 `/usr/local/bin/docker`，只接受从实际 core/guard inspect 和 netns 读回的私密 profile。

```sh
python3 -B qa/local-mcp-search/run.py \
  --source-root /absolute/approved/product/source \
  --source FULL_APPROVED_SOURCE_COMMIT \
  --core-image-source APPROVED_CORE_IMAGE_SOURCE_COMMIT \
  --image billionmail-core@sha256:APPROVED_LOCAL_IMAGE_DIGEST \
  --output /absolute/fresh/private/qa-output
```

先用原 production 值运行原 `rendered` validator，再派生 QA 配置：独立 IPv4 `172.29.251.0/24`、ULA `fd2a:7c19:38::/64`，冲突即停；删除 broker egress 和所有 host ports。PG 仅 none 网络与 Unix socket，core 保持原 guard namespace、原能力和安全配置。只在 QA 中打开 MCP、日限额 5，使用合成业主及凭据。原 production 服务、白名单、TLS/SSRF 校验与桥权限不改。

QA bootstrap 导入现有 `qa/local-ai-functional` TLS helper 和实际 production broker/policy/upstream；仅在测试进程中将 DNS/PinnedHTTPS 连接指向本地合成 TLS 服务。完整 CA/主机名验证仍启用，无真实 provider 请求；Serper 仅验证公开集成协议，真实账户未验。凭据由原 HTTPS UI API 保存，token 经真实 owner API 签发，私密原值仅存本次 0600 token-file，不进公开收据或 argv。

`--source` 必须等于所选产品 checkout 的 SDK commit；镜像可能仍来自经独立 tree 等值核验的较早 core commit。收据分别写 `sdk_source_commit` 与 `core_image_source_commit`，不得把 SDK 单独修复声称为镜像重建。

验收顺序：

1. SDK stdio 经固定 Docker 桥分别读取两个新 token 的两项工具与配置状态；legacy WA token 保留旧工具、新旧相互拒绝。此阶段 provider counter 必须为零。
2. Codex-search 显式 Brave、Claude-search 显式 Serper，各执行一次真实 Go adapter→broker→本地 TLS 请求。结果临时返回，邮箱/WhatsApp 来源保持未核验，`?text` 已规范化；重复 request_id 拒绝，counter 仍各一。
3. owner API 撤销两个新 token；SDK list/call 立即拒绝，provider counter 不再增加。
4. SQL 只读核对公司、联系人、发现运行、本地搜索运行、WA 身份/草稿均无新增；调用审计、两条尝试及两个独立日计数完整，摘要不含 query、request_id、Key 或联系人正文。
5. 精确校验 owner/project 后移除本轮资源并读回 container/network/volume 清理结果。结果保留 `desktop_clients_verified:false`、`real_provider_account_acceptance:false`。

`production-render-private.json`、`compose-private.json`、private-state、private-certificates、private-sdk 都是私密测试控制材料；不要公开。可共享收据仅 `result.json`、status/preview/revoked 三个摘要，其中不保留原搜索结果、联系人或凭据。失败尝试同样保留，不覆盖或伪报成功。
