# 本地临时搜索 MCP：最小权限源码

基线 `8648ee0f`；本阶段是独立源码及合成测试，不表示 Codex/Claude 桌面已接入。既有邮件、WhatsApp、草稿、名单等工具保留，既有 token 不升级、不撤销。用户本地实例、guard、客户端配置及服务器不在本次改动范围。

## 两个新工具

| 工具 / scope | 行为 |
| --- | --- |
| `sourcing_search_config_status` | 五家或指定一家脱敏配置、本客户端本系统日限额；零提供方请求、不返回 Key。供应商账号余额固定标为 unknown。 |
| `sourcing_search_preview` | 明确供应商、参数、确认及唯一 request_id 后执行单次 1–10 条临时搜索；复用原页面 `PreviewLocalProvider`，不保存搜索结果、公司或联系人，不入队列、不重试或发送。 |

供应商为 `brave / serper / tavily / exa / hunter`。Hunter 必须提供明确公司 domain；其他供应商必须提供 query。渠道 any/email/whatsapp 是检索意图，结果、联系方式及供应商状态继续沿用原服务的“未核验”语义。限制与不支持的筛选由原结果 `unsupported_filters` 返回。

新签发搜索凭证只允许客户端 ID `codex-search`、`claude-search` 获得新 scope；该搜索权限组合不能获得或调用旧 scope。旧客户端即使手工请求新 scope 也拒绝。新客户端的预设仅这两个 scope。升级前合法且恰好同名的纯旧权限凭证保留原有权限，不修改旧行，也不获得新 scope；任何混合新旧 scope 的凭证均拒绝。Go 在每次工具调用、扣额前、提供方请求前及结果返回前复核有效 token/角色/scope；关闭能力或撤销后立即拒绝。

需要所有能力变量字面 `true`：`BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED`、`BILLIONMAIL_OKWHIP_MCP_ENABLED`、`BILLIONMAIL_OKWHIP_BM4_ENABLED`、`BILLIONMAIL_OKWHIP_U1_ENABLED`、`BILLIONMAIL_OKWHIP_U3_ENABLED`、`BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED`。源码不会替用户启用这些变量。

## 预算、重复请求与超时

操作员需显式配置 `BILLIONMAIL_OKWHIP_MCP_SEARCH_DAILY_LIMIT`；示例 `5` 表示每客户端、每天 UTC、跨五供应商合计最多五次尝试保留。只接受规范十进制 `1..100`；缺失、空白、前导零或非法值全部禁止新 MCP 预览，配置状态仍可读取。原页面预览与旧工具预算不受此新限额改变。

这是本系统的保守尝试限额，不能代替供应商套餐额度或余额。它不保证实际费用。日额度在任何提供方 I/O 前通过数据库事务原子保留；并发不能越限。超时、取消、撤销、失败或未知结果不退额度，因为请求可能已到达提供方。同客户端 request_id 永久去重，跨提供方、参数、日期或 token 轮换重复均拒绝，不能拿旧结果自动重放或自动补请求。需另一次明确用户动作和新编号才能尝试。

沿用现有每客户端 60 次/分钟调用门禁。新预览整体 context 最多 6 秒（含数据库、broker、DNS/TLS、响应体），继承客户端更早的取消；SDK 默认 8 秒、Go 入口 10 秒、原提供方服务最多 15 秒，取最早期限。取消后不承诺提供方未计费。新工具失败清理与工具工作共享同一期限；到期后不再另加旧工具的独立三秒清理。若失败审计无法在期限内更新，保留 started 审计及已消耗的尝试记录，作为未完成/不确定状态，不冒称成功或退费。

预览参数示例（全为合成值，不应自动执行）：

```json
{"provider":"brave","query":"synthetic bakery distributors","count":5,"country":"US","search_lang":"en","contact_channel":"email","request_id":"synthetic-unique-001","confirm":true}
```

返回 `{preview,local_budget,may_charge:true,automatic_retry:false,billing_after_cancel:"unknown"}`。`preview` 是页面原有 `LocalSearchPreview`；`local_budget` 含 configured/daily_limit/reserved_attempts/remaining_attempts/reset_at/unit。

## 加法迁移与审计

仅新增 `okwhip_agent_search_daily`、`okwhip_agent_search_attempts` 两张元数据表。前者按 client/day 唯一；后者按 client/request_hash 唯一。记录提供方枚举、保留状态、call/token ID、时间、请求编号及输入 SHA256；不存 query/domain 正文、Key、结果或联系人。原调用审计仍只记摘要和结果摘要。事务失败不能留下部分扣额；日限额用尽也记录拒绝的编号，之后不能悄悄重试。

`InitializeTx` 的重复执行不改已有 token scopes、身份或审计。新角色权限元数据不向旧 token 添加权限。合成 PostgreSQL 测试覆盖旧表数据保持、并发扣额、重复请求、存储失败、取消、撤销和双向越权。

## 验收边界

后端测试的 HTTP catalog/status/拒绝使用真实 Go+临时 PG；成功预览适配器测试显式注入合成服务依赖，不声称请求了真实供应商。原五家服务协议联测证据另见本地功能版收据，不能代替新 MCP 实际运行验收。

私密 token-file、固定本机 docker-exec bridge 的 SDK 源码/fixture 随本阶段另行审查。当前不新增公网端口、不放宽 guard、不启动用户实例、不签发真实 token。实际接入还需操作员配置能力和预算、在原 UI 分别签发两种新客户端 token，完成固定本机桥的实例归属检查及两个桌面分别列工具、显式调用、审计读回、撤销拒绝的真实验收。桌面客户端未加载或未验时必须明确标注，不能把合成 SDK/PG 测试称为双桌面接管。
