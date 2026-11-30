# 本地 AI 功能版验收（2026-11-30）

这是独立本机功能版本的验证记录，不是 CloudCone 部署、真实供应商账号验收或邮件投递验收。

- 产品源码：`497a2fa91df8fac4b2b94359a6768d3922526ba5`，基线 `8428f3b2`。
- 本机 amd64 镜像：`billionmail-core@sha256:18486e57e634e6b677361e921391b22ea8c3d0b61b61790129215348215c1540`，未推送镜像仓库。
- 文档后续提交不改变上述已验产品源码、二进制或前端产物。

## 实现与优化

保留原版中文布局、OK Whip Logo、侧栏首项 WhatsApp 和返回原后台入口。四家 AI 分别配置：OpenAI、DeepSeek、千问（国内/国际/美国区域）和 Claude；Claude 经原生 Messages/SSE 适配。API Key 加密持久保存、只返回 `hasApiKey`，输入留空保留原值，保存和启用不自动请求供应商。

新增明确的模型检查和单次生成测试、独立 Brave 设置、临时公网搜索。临时搜索支持关键词、国家、语言和 1–10 条结果，仅响应/页面内存展示，没有保存或转客户入口。持久发现仍须存储权利；浏览器设置、篡改请求或遗留配置文件不能授予该权利，默认关闭，须业主书面确认套餐名称和日期后另行配置。

优化原 AI 编辑器的 SSE 分块、取消、失败恢复及保存错误处理；保存草稿留在编辑器，不导航发送任务。新增仅本地能力标记为严格 `true` 时的无发信域名草稿入口，支持 AI、HTML 和拖拽模式。内部草稿空间不创建发信域名、不抓取品牌、不修改实际发信设置。无 Key 可创建空草稿，实际生成仍需配置并选择模型。

## 已完成验证

| 范围 | 结果与边界 |
| --- | --- |
| Go 全回归 | build/vet/test 全部退出 0；806 条通过事件、47 个通过包、0 失败；17 个既有手工跳过逐项匹配旧基线，未计作通过。源码前后均为固定 SHA 且干净。 |
| 前端 | 42 项针对性测试通过；普通/本地构建均通过；97 样式、94 图标、28 MDI，缺失为 0。仅退役编辑器的发送图标。继承的 7 项 TypeScript 诊断仍存在，本轮修改文件为 0；不能称全项目类型检查通过。 |
| 镜像 | amd64 ELF、提取二进制 SHA、282 个静态文件逐路径 SHA、原基础层前缀及 35 个保留 runtime 模块检查通过；无完整私钥/API Key 指标。只创建并清理自有打包容器。 |
| 实际应用协议联测 | 真实 Go/PG/Redis/生产 broker 模块，对独立隔离 TLS 协议 fixture；四家保存/留空/脱敏、带认证模型检查、单次生成/usage、错误脱敏和重启保留通过。19 次合成供应商请求；不是四家真实账号成功。 |
| 搜客 | 无存储权利时临时搜索成功、篡改权利无效、持久发现拒绝，PG 发现记录为 0；仅 QA 操作员阶段切换合成权利后，发现/读取及重启保留通过。实际用户实例仍无存储权利。 |
| 草稿 | Claude 原生流式响应经生产适配器进入原 chat/template 控制器；AI、HTML、拖拽三种草稿保存/读取/重启 SHA 一致，无发信域名。 |
| 浏览器 | 原生 loopback 浏览器登录成功；原中文侧栏/品牌/WhatsApp 首项/返回入口可见。无域名、无 Key 新建 AI 空草稿，手输合成 HTML、保存后留原编辑器，刷新后 iframe 正文仍一致。没有手造 Cookie 或跳过证书警告。 |
| 禁发 | 9 个发送/邮件入口在初始、权限阶段及重启后共 27 次检查全部拒绝；没有邮件服务、Docker socket 或实际发送。 |
| 入口隔离 | 仅 broker 的 `127.0.0.1:4361→80` 发布；本机局域网地址连接拒绝；错误 Host、绝对 URI、CONNECT、UI 入口的内部 broker 路径拒绝。入站负例的 broker 出口计数增量为 0，8088 无宿主发布；错误 token/来源拒绝。 |
| 持久与密钥 | 私密目录 0700、文件 0600；供应商配置跨容器重建保留；独立 master/token 只读挂载，不在 PG 卷或数据备份内。用户交付状态与所有合成验证状态分离。 |

主机层出站与应用协议边界另有针对性 fixture：新 guard 的双栈允许/拒绝计数、HTTP 回复、DNS/网关/SMTP 拒绝及 broker 中断恢复通过。该检查不等于服务器防火墙已部署。

## 收据与复核

本机原始收据保留在项目根 `artifacts/local-functional-ai-validation/`（不公开私有状态、证书、账号或原始请求）：

- `regression/final-result.json`、`regression/attempt-497a2fa9/`：全回归及精确跳过集合。
- `regression/frontend-draft-result.json`：最终前端构建和样式。
- `delivery-frozen-image/validation-result.json`：最终产品镜像。
- `functional/run-497a-final-1/`：实际应用三阶段联测；TLS fixture 保留证书链/主机名校验，无公网 egress。
- `ingress-negatives-497-final.json`、`delivery-runtime-validation-result.json`：最终本机入口与私密持久验证。

生产 broker 没有 fixture 环境开关；测试 bootstrap 仅在专用 QA 项目中导入并替换 TLS 测试连接，差异与源码 SHA 在收据中单独列明。旧失败收据没有覆盖或改写。

## 尚待真实配置

用户在本机页面自行填写四家实际 API Key、模型和独立 Brave Key 后，才能验证其账号/地域/模型/额度。没有读取或代填真实 Key。公开源码不包含私密运行状态。网页 HTTPS GET 仅此 local profile 使用，生产 profile 须另审；服务器、邮件与 WhatsApp 实际投递均未启用。通用化配置仍仅预留，没有启动第二业务或多租户。

## 后续联网和五服务批次

上述 497 产品收据保留不改。DNS 修复 `9ce1cee6` 已经 PR #27 合并；新增搜索与导航批次 `d366ad50` 已经 PR #28 合并。第二批独立镜像为 `billionmail-core@sha256:660ba910499db156c4f13cfce5dcc9eaa02bf203639792c7507c26557f554692`。

| 范围 | 新批次证据与边界 |
| --- | --- |
| 真实 DNS / TLS | 生产 broker policy 经仅全 synthetic-IP 时的固定 DoH、完整公网地址检查和 pinned TLS，对 11 个官方 AI / 搜索主机完成严格证书与主机名握手；0 次供应商 HTTP、0 Key、0 计费操作。没有更改 Mac 代理或 DNS。Python 3.14 的完整响应关闭 socket 回归通过，早先失败收据保留。 |
| 新增服务 | 独立“设置 → 搜索与获客 API”，Brave / Serper / Tavily / Exa / Hunter 各自配置、显式单次预览；联系方式意图、来源和未核验状态见 `LOCAL-SEARCH-PROVIDERS.md`。 |
| Go / 前端 | build / vet / test 均通过，812 条 pass、47 包、0 fail，17 个旧手工 skip 集合不变；测试期间仅 git commit，862 个 Go / MCP 文件 SHA 前后完全相同。前端 55 项测试通过，normal / local 均 283 个资源，97 / 94 / 28 样式图标检查通过；继承的 7 项 TypeScript 诊断不变。 |
| 镜像 / 协议 | 固定 d366 / 660 镜像 amd64、二进制与逐资源 SHA 通过。真实 Go / PG / Redis / 生产 broker 导入模块，经隔离 TLS fixture 的四家 AI 与五家搜索通过；新增四主机各 2 次合成预览，重启后 Key 保持。三类草稿重启保持，27 次禁发拒绝；临时预览没有新增公司 / 联系人 / 发现记录。不是供应商真实账号验收。 |
| 同用户升级 | 公开 runtime 25 文件与源码 SHA 一致；仅变更 CORE_IMAGE，保留既有 owner、私密密钥、用户配置和数据。用户指定登录在升级后和重启后均实际通过。4350 → 4360 → 4361 路由与 5 服务健康通过；没有读取 AI Key 或执行 provider 操作。 |
| 浏览器首轮 | 保留旧 QA 浏览器会话时，实际页面未通过：仍有 TTL 的旧 JWT 被后端 HTTP 401 拒绝，前端错误分支没有清会话，退出确认也被 API 拒绝困住。该问题须独立修复并回到浏览器复验；上述 API / 镜像通过不代表浏览器已通过。 |
| MCP / 服务器 | 新四服务没有新增 MCP action；既有 SDK fixture 不等于 Codex / Claude 双桌面实接管。CloudCone 未部署，本地合并与运行不能写成服务器上线。 |

新增收据仍仅在本机 `artifacts/local-functional-ai-validation/`：`live-public-tls-9ce.json`、`regression/attempt-search5-frozen-1/`、`regression/frontend-search/`、`search5-frozen-image/`、`functional/run-d366-search5-final-1/`、`search5-user-final-validation.json`、`browser-d366-stale-session.json`。不公开私密运行状态或凭据。

### 旧会话恢复窄修

仅修正 Axios HTTP 401 错误分支和显式退出清理：失效登录先清本地会话再跳登录；HTTP 403 或普通请求断网不登出；显式退出即使 API 拒绝也完成本地清理和确认框回调。没有放宽后端认证、Cookie、安全路径或网络边界。

针对性测试装载实际 API 与 Pinia store 模块，先在旧代码复现 2 项失败，再验证 HTTP 401、403、旧 body-code 401、退出失败 / 成功、真实 Pinia 持久状态清理和原请求取消行为。旧 55 + 新 5 共 60 项通过；normal / local 构建均为 283 个资源、97 / 94 / 28 样式图标无缺失，继承的 7 项 TypeScript 诊断逐字不变。Go / provider 源码未改，不重复这些已有全链。收据为 `regression/auth-recovery/`。此时实际浏览器复验因 Mac 锁屏等待用户本人解锁，不能记为已通过。

解锁后的真实 IAB 浏览器已验证旧预览会话经 4360 入口返回 4361/login，指定账号实际登录成功，概览页菜单顺序正确，五家配置实际读取；显式退出确认关闭并回到空白登录页，再次登录成功。PR #29 已合并。此轮没有输入搜索 Key 或调用真实 provider。

### 并发能力读取窄修

实际浏览器随后复现：全页刷新搜索设置，页面能力检查成功，但 Header 的同一版本请求被全局重复请求取消，导致版本显示 `--`、条件菜单不显示。仅在版本 helper 中合并同登录 / 来源 / 查询的未完成请求，结束即清除，不缓存能力响应；旧上下文迟到响应拒绝。全局请求取消和权限规则保持。搜索配置状态改为中文，并明确“已保存配置（待测试）”。

新增 10 项使用真实 Axios 的离线 adapter 测试，旧代码 6 项失败，修后共 70 项通过；normal / local 构建、283 资源、97 / 94 / 28 检查通过，7 项继承 TypeScript 诊断不变。源码收据 `regression/version-concurrency/`；新镜像和实际刷新复验在该次发布后记录。
