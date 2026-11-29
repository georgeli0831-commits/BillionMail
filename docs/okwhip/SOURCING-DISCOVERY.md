# U3b：外部关键词发现

此功能在原版中文控制台的 AI 中心内调用已配置的官方 Brave 搜索 API，一次运行只取一页。搜索结果是**未核实的网页线索**，不是已确认公司资料，不自动创建候选公司、联系人、开发台账或邮件任务。用户可审阅来源，再自行录入公司名与官网，后续交给 U5 研究与筛选。

## 配置与权限

依赖原 U3 搜索开关和 U3/U1/BM4。复用 `SOURCING-SEARCH.md` 的 Brave enabled、API key、storage-rights 三项服务端配置。没有 key 或未确认存储权利时，不排队、不建运行记录、不发网络请求。状态页的“已配置”只表示配置条件具备，不证明余额、连通性、账户许可或合同已由系统验证。

`Discover(ctx,input,principal,actor)` 与 `GetDiscovery(ctx,id,principal)` 都由共享 UI/MCP 适配器调用。新增 scope 为 `sourcing_search_discover` 和 `sourcing_search_discovery_get`，旧 token 不自动获得。服务端重新读取当前账户角色及 MCP token 的有效期、撤销和 scopes；不能信任传入请求正文里的身份。

队列内存储服务端构造的 principal（账户、客户端、token ID、scope 名称）和受信 actor，不存原始 bearer token、Brave key 或请求头。执行前、可能付费请求的预算预留前、结果提交前都重新授权。撤销后不会继续读取或保存供应商结果；历史结果读取也受当前配置及 storage-rights 控制。

## 输入、筛选与诚实标注

`DiscoveryInput` 包含确切策略 ID/版本、完整 canonical filters v1、query、count 1–20、offset 页号 0–9、search_lang 和 ui_lang。策略当前须 active，选定不可变版本须允许 `web` 来源。query 沿用 adapter 的 600 字符/75 词上限，不自行把含糊文字翻译成公司事实。

- query 原样交给提供方并列入 applied，表示搜索意图，不保证每条结果符合该词。
- 国家只有一个且为两字母代码时传入 provider country，列为 `provider.country_hint`。它是本地化提示，不能当成公司注册国或真实采购地区的验证。所有非空公司国家条件仍列为 unsupported，避免把本地化当成已执行公司筛选；多个国家或非代码国家值不会传给提供方。未传 country 时，Brave 官方当前默认 US 本地化；界面标为提供方默认 US，不宣称全球不限。
- 搜索语言和界面语言分别传递。提供方不接受时明确失败，不悄悄丢弃。
- 所有生效的客户资料筛选（include_all/include_any/exclude、州、行业、公司类型、规模、采购日期/产品/HS/次数、官网/邮箱、证据完整度）都保留在输入快照并列为 unsupported。此页不会把搜索排名或 snippet 当作已经执行公司资料筛选。
- 不将海关 `purchase.from/to` 映射为 Brave freshness：网页年龄与出货日期是两件事。
- 本次 filters 与保存策略不一致时 `filters_overridden=true`，不修改策略版本。后续在候选池或 U5 才能按有来源的公司资料处理这些条件。

公开结果沿用 adapter 的固定官方 HTTPS、无代理/无重定向、7 秒/1 MiB 上限、无自动重试、HTTPS URL 去重与标题/摘要长度限制。结果标题和描述仅纯文本渲染；不当作事实证据。直接网页取证另走受保护的 `sourcingweb`，不能描述为绕过 Brave 存储条款。

## 持久任务与预算

`DiscoverySchemaStatements()` 只在启动事务中执行，不在请求时建表。独立队列表与幂等审计表拥有 created_at/updated_at、输入哈希、可信 actor 和运行 ID。

1. Discover 在同一事务预留一个运行和一个搜索请求，写幂等审计，并执行 MCP `Actor.AfterTx`；成功响应是 queued，不宣称搜索已完成。
2. `StartDiscoveryRuntime` 后台取任务。数据库全局串行领取与 active lease 检查保证多个 runtime 合计最多一个外部请求并发；队列处理周期 250ms。
3. 预算尝试在外部 I/O **之前**持久写入 `requests_used=1`，然后只调用一次 adapter。每运行硬上限为一个请求，不翻页、不重试；新一页需要用户新提交一次运行。
4. 正常结束保存结果与状态。取消、超时、权限/权利撤销或提供方失败清空结果并保留安全错误码。`requests_used` 是保守预留的可能计费尝试，不是供应商实际账单。失败且 used>0 时 `charge_uncertain=true`，不能证明对方没有计费。
5. worker 总 deadline 10 秒、lease 30 秒。进程停止会取消实际请求 context，并尝试写 interrupted。崩溃后的 expired running 只变为 interrupted/WORKER_INTERRUPTED，绝不自动重新发请求；尚未开始的 queued 可以由 runtime 接手。
6. 相同 actor/key/输入重试读取同一运行的当前状态并执行本次 MCP 审计，不会重复付费请求；不同输入复用 key 为 conflict。没有结果时也不能通过重试静默制造第二次尝试。

`max_queries` 是所选策略对**本次运行**的上限，系统当前每 run 只用一个；它不是所有历史运行共享的每日/月度账户总额。界面和 MCP 应同时显示 requests_reserved、requests_used 与 max_queries，不显示未经确认的美元硬上限。外部搜索不调用模型，token 与模型调用量为零。停止网页等待不代表取消已提交的服务端发现任务；运行状态需轮询 GetDiscovery 读取。

## 接入和验证范围

启动注册需按顺序执行 search + discovery schema；模块开启时由应用生命周期启动 runtime 并在退出时 Stop。HTTP 约定：`search/discover` 输入 `{input,idempotency_key}`，`search/discovery_get` 输入 `{run_id}`。路由、catalogue、UI 与启动集成由 root 完成，本文件不等于这些验收已通过。

合成 PostgreSQL/race 测试覆盖 queued 审计回滚、canonical filters/bounds、并发同意图幂等、不可重复付费请求、权限/权利撤销前后、历史结果阻断、实际 context 取消、崩溃 lease、多个 runtime 串行及实际数据库角色停用。测试的搜索为私有合成 seam，未使用真实 key、供应商余额或客户数据，不是实际双桌面 MCP 或真实 Brave 账号验收。

官方参数依据：[Brave Web Search API](https://api-dashboard.search.brave.com/api-reference/web/search/get)，2026-11-30 核对 country 默认 US。
