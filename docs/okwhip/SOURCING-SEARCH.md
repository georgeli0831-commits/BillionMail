# U3b：候选公司关键词筛选

此模块在原版中文控制台内搜索已导入的候选池。它不调用模型、不确认潜客、不发邮件；AI 研判是单独的 U5。UI 和 MCP 调同一个 `sourcingsearch.Store`。

## 开关、范围与快照

- `BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED=true`，默认关闭；依赖 U3、U1、BM4 同时开启。MCP 仍受原 MCP 总开关及单客户端 scope 控制。
- 每次运行指定策略 ID、**确切策略版本**、完整 v1 filters 和每页数量（1–50）。策略当前须为 active；使用选定的不可变版本中的公司数量上限和所需字段。
- 本次筛选可以临时覆盖保存的策略筛选；`filters_overridden` 明示不同，运行保存实际完整条件，但不修改策略。用户点击保存为策略时才创建策略新版本。
- 本地源搜索该策略名下的候选公司，包括不同进入版本；不悄悄混入其他策略。每个命中保留公司 ID 和当时版本。
- 每次最多扫描策略 `max_companies`，上限 1000；按公司 ID 倒序取样。存在更多记录时返回 `source_truncated=true, truncation_reason=max_companies`。不是对整个资料库的完整统计。
- 持久结果摘要另有 8 MiB 上限。达到上限会明确返回 `snapshot_bytes` 和已扫描计数；最后已评估但未保存的记录计入 `counts.omitted`，不会伪称已扫描余下公司。
- 公司行共享锁、全局禁止联系共享锁及同事务证据/联系人读取固定本次资料；后续修改不改变已有结果。读取证据和联系人分成每批 16 家，避免一次加载整个候选池的所有附件资料。
- 结果按已匹配、待补资料分组。只有已应用条件全部通过的公司进入 `hits`；需要补资料的进入 `unknowns`；已排除和已明确不符合条件的只计数。`include_any` 是 OR 组，组内某个词未命中不代表整家公司未匹配。

## 条件与来源

使用仓库唯一的 filters v1 JSON Schema。每个关键词列表最多 20 项，每项 100 字符；服务端与 UI/MCP 的限制一致。

- exact：大小写不敏感的字面短语。拉丁字母/数字词有词边界，避免 `US` 命中 `customer`；中日韩文字按字面子串匹配。
- fuzzy：包含 exact；另做有限英语后缀处理（复数、`ies`、`ing`、`ed`）和连续词匹配。至少 5 个字母的词可有 1 次 Unicode 字符插入、删除或替换；不把交换两个字符算一次，不对数字编码做近似匹配，不推断翻译或使用 LLM。
- 每家公司关键词语料最多 8000 字符：当前公司字段优先，随后为有来源的事实值。`corpus_truncated` 明示达到上限；未找到的关键词转为 unknown，不能把未检索部分当作已排除。
- 国家、州、公司类型、行业和规模比较已记录值（大小写不敏感）。缺失值是 unknown；不会自动猜国家、行业或买方身份。
- `website/public_email=missing` 表示“尚未记录（不代表公司没有）”；required 且未记录时为 unknown。公开公司邮箱要求 company_site/official_listing 来源及 URL；供应商核验状态不等于公司公开发表邮箱。
- 每个条件带当时值、matched/failed/unknown/unsupported、中文原因和 cited/uncited/unknown 来源状态。cited 仅表示记录有引用，**不表示服务端独立核验了网页或文件**。导入依据为批次、客户端声明行号和采集时间；联系人资料最后保存时间与未知采集时间分开。公开邮箱存在性不依赖核验通过，无效邮箱仍算已有公开记录，并明示不可据此发信。
- 证据完整度按策略 required_fields 的已有引用事实比例计算；未设置时使用 name/domain/country/entity_role/company_type/products。website/domain 和 email/public_email 合并计数，不凭空提升比例。

## 海关筛选的真实能力

当前公司资料只有一条 `shipment_date` 和一个 `shipment_count`，没有逐票历史。

- 日期条件比较已记录的单条日期。
- 单独设置次数条件时比较**记录的出货总次数**，不宣称完整历史或固定期间频率。
- 同时设置日期区间和最少次数时，区间内次数为 `purchase.min_shipments_in_window`，明确列入 unsupported，显示“此来源不支持区间内出货次数，未筛选”。日期仍照常比较；不会把总次数伪装成区间次数。
- HS 编码只比较资料内的字面编码，不推断编码含义或宣称已核对关税目录。

已排除、禁止联系域名、全部已记录邮箱禁止联系、货代/报关行、明确滥用事实优先排除。部分邮箱禁止联系时进入待审核，并保留每个地址的独立状态。买方身份 unknown 不当作已确认买家。含糊的 party catering 不因单词 party 自动排除。

## 持久运行、分页与预算

- `Start(ctx,input,Actor)` 返回第一页；`GetRun` 返回运行快照；`Results` 返回后续页。读请求不建表、不重做搜索。
- `Page.total = matched + unknown`，`hits + unknowns <= limit <= 50`。结果页可换成其他不超过 50 的 limit；UI 沿用 run.limit。`result_pages` 根据初始 limit 计算。
- `pages_used=1` 表示本地有界源扫描。外部搜索请求、抓网页、模型调用和 token 用量均为 0；`budget_used.local_rows` 为实际扫描数。没有虚构美元硬上限。
- 新运行以 actor + idempotency_key 去重；同一 key 的不同输入拒绝。审计、结果行、运行记录以及 MCP `Actor.AfterTx` 同事务写入，重试也执行共享审计回调。
- 每次运行随机 ID；分页游标含本次运行密钥的 HMAC，长度受限且绑定运行和位置。客户端不能用游标构造任意 SQL 偏移。
- 停止前端等待只表示不再展示该请求；没有服务端取消接口时不能声称已经取消服务端任务。U5 的长任务单独实现取消。

## Brave 适配器（未自动启用）

`BraveConfigFromEnv()` 读取：

- `BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED`
- `BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY`
- `BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED`

还需要本模块依赖开关开启。未配置返回 not_configured；未确认存储权利返回 storage_rights_required，均在任何网络请求前返回。状态只表示配置情况，不是连通证明，也不表示账号有余额或所有用途都被许可。密钥不返回 UI/MCP。

适配器只调用官方 `https://api.search.brave.com/res/v1/web/search`，每次至多一个请求，无自动重试。标准 TLS、禁重定向、无代理、7 秒超时、1 MiB 响应上限。q ≤600 字符/75 词，count 1–20，offset 是 **0–9 的页号**。country/search_lang/ui_lang 分开传递并检查格式；具体枚举不被本地猜测，提供方不接受时明确报错，绝不丢弃参数。freshness 是网页年龄，不是海关出货日期。`requests_used` 记录尝试次数，在网络 I/O 前预留；超时不能证明提供方没有计费。

关闭拼写改写和装饰，限定 web 结果，按 HTTPS URL 去重；只有提供方声明有后续结果且未达页号 9 时才给 next_offset。返回标题、简介和 URL 只作为临时发现资料，不是公司事实；此函数不写任何数据库或日志，网页取证必须另走受保护的直接抓取服务。没有调用真实 Brave 账号的测试证明。

当前 [API 文档](https://api-dashboard.search.brave.com/api-reference/web/search/get) 和 [分页说明](https://api-dashboard.search.brave.com/app/documentation/web-search/query) 于 2026-11-29 读取。2026-09-01 的 [ToU](https://api-dashboard.search.brave.com/app/documentation/general/terms-of-service) 限制持久保存 Search Results 的任何部分，未找到 URL 豁免；[官方 FAQ](https://brave.com/search/api/) 要求持久存储另有 storage rights。存储权利开关须由业主按实际协议确认，不代表其他使用限制自动解除；禁止将服务用于未经请求的大规模邮件等不许可用途。不能把独立抓取描述成规避条款的保证。

## 验证

合成 HTTPS 测试验证：未配置/未确认时零请求、页号语义、参数边界、URL 去重、拒绝重定向、429 不重试、超大响应及取消。Go 单元测试还覆盖词边界、有限 fuzzy、OR、unknown、引用与独立核验分离、截断语料及不支持的区间次数。

隔离 PostgreSQL 测试入口：`U3_SEARCH_TEST_POSTGRES=true`，必须经项目 `artifacts/u2-validation/run-fixture.py` 全局租约并使用 `go test -p 1`。覆盖不可变快照、分页篡改/跨运行拒绝、并发幂等、同事务回滚、来源范围、禁止联系、版本和数量上限。实际执行结果由当次 QA 报告给出；本说明本身不是通过证明。

运维确认：`BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED=true` 仅能在业主本人确认所购具体套餐/协议包含保存搜索结果权利后设置，或依据业主明确书面确认代设。运维记录须写明套餐或协议名称、确认日期、确认人和证据位置；不得为验收或便利而开启。合成测试的临时 seam 不构成生产权利确认。
