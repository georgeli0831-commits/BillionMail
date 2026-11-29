# 客户开发网页证据抓取

本模块是 U3b/U5 的独立基础组件，尚未接入页面、任务队列或 MCP。当前只读取调用方明确给出的公开 HTTPS 文档，不搜索、登录、采集邮箱、调用模型、持久保存网页或发送邮件。UI/MCP 的权限、来源权利、运行预算和功能开关由上层共享业务服务执行。

## 接口与结果

`sourcingweb.New(Options) (*Fetcher, error)`；复用一个进程级 Fetcher。

`Fetcher.Fetch(ctx, url) (Page, error)`。

`Fetcher.FetchBudget(ctx, url, beforeRequest func(context.Context) error) (Page, error)` 在每次实际 HTTP 尝试前调用可信服务端预算钩子，包含 robots 与重定向。拒绝会在拨号前终止；通过 `errors.Is` 可识别原预算错误，错误消息不会暴露其内容。钩子不来自 JSON，不能修改网址/私网/TLS/robots 边界；必须及时返回并遵守上下文。`Fetch` 等同于不传钩子的 `FetchBudget`。

`Page` 包含 `source_url`（通过检查后的最终地址）、`retrieved_at`（Unix 秒）、`text`、`content_hash`（规范化纯文本 SHA256）、`content_type`。结果属于独立网页读取记录，不证明搜索结果的存储权利，也不能当作绕过搜索供应商条款的方法。

`Options` 默认总超时 10 秒、同一注册域名两次请求至少间隔 1 秒、robots 缓存 1 小时、最多 4 个并行 Fetch。可调整范围分别为 >0 且不超过 10 秒、1 秒至 1 分钟、1 分钟至 24 小时、1 至 8 个。生产构造函数不接受自定义 resolver、dialer、代理、TLS 或私网例外。测试缝仅在包内部使用。

## 抓取边界

- 仅 HTTPS 443，拒绝用户信息、fragment、反斜线、控制字符、本地主机名和非公开 IP；国际域名按 IDNA 转换。保守拒绝 IANA 特殊地址、云 metadata、IPv6 过渡地址和 `cdn.billionmail.com`。
- DNS 的全部返回地址必须公开。每次新连接重新校验，并直接拨号到已校验的 IP；不进行第二次主机名解析。关闭连接复用及环境代理，TLS 验证保持开启。
- 手动跟随最多 3 次重定向；每个目标重新验证网址、DNS 和自己的 robots。不会转发 cookie、认证或 referrer，不启用 cookie jar。
- 页面只接受 HTTP 200 的 HTML/纯文本，解压后最多 1 MiB；字符集转换后的内容也受同一限制。网络、DNS、TLS、robots、频率等待、转换和文本遍历共享总超时与取消上下文。
- HTML 只转纯文本，不执行 JS，也不加载图片、框架或外链。移除 script/style/noscript/template/head 等内容及明显 hidden、aria-hidden、inline display:none/visibility:hidden 区域；不声称实现浏览器完整 CSS 可见性计算。结构栈最多 512 层。
- 按注册域名共享节流，避免用子域名绕过；robots 缓存与频率表各最多 256 项，缓存加载合并并发请求。超容量或无法取得允许规则时拒绝抓取。

## robots 策略

产品标识为 `OkwhipSourcingBot`。采用 RFC 9309 的组匹配与合并、大小写规则、最长规则、Allow 同长优先、`*`、`$` 和 percent-encoding 比较；robots 自身隐含允许。404/410 视为文件不存在，401/403 拒绝，其余非 200、网络/TLS 错误、无效编码及超限均停止。

项目要求的 **64 KiB robots 大小上限和 3 次重定向上限比 RFC 建议更保守**。RFC 的完整解析能力要求至少 500 KiB，重定向建议至少 5 次；因此本模块不宣称完全符合 RFC 的抓取兼容性。超出项目上限时直接停止，绝不会截断规则后继续抓取。robots 允许也不代表网站条款允许采集或再利用内容。

## 预算与集成

一个 Fetch 是一个逻辑证据页，内部可能请求 robots 和若干重定向目标；不能把逻辑页面数直接报告成精确 HTTP 请求数。外层通过 `FetchBudget` 原子预留 HTTP 尝试额度，缓存命中的 robots 不计新请求，DNS/连接失败的尝试已预留且不自动退还。预算拒绝和调用取消不会污染共享 robots 缓存，也不会无限累积未来的频率占位。模块不自行决定美元预算、每日额度或来源存储许可。

默认不会访问任何真实网站。调用方保存结果前必须完成来源/权利校验；搜索供应商返回的 URL、标题、摘要和排名的权利不能由本模块替代。

## 验证

在 Go 1.26.0、现有 `golang.org/x/net v0.35.0` 下运行，没有更改共享依赖或工具链：

```
GOCACHE=/private/tmp/billionmail-go-cache go test -race -count=1 ./internal/service/okwhip/sourcingweb
ok  billionmail-core/internal/service/okwhip/sourcingweb  1.834s

GOCACHE=/private/tmp/billionmail-go-cache go vet ./internal/service/okwhip/sourcingweb
# exit 0
```

23 个顶层测试涵盖初始/混合 DNS 拒绝、连接固定 IP、DNS 换址、相同主机重定向重新解析、跨主机 robots、TLS 验证、robots 规则与缓存、并发、频率与取消、大小/压缩响应限制、文本清理及每 HTTP 尝试预算。网络测试只用临时本地合成 TLS 服务，通过内部测试缝把已校验的公开测试 IP 拨到该服务；没有请求外网、真实客户或上游供应商。默认沙箱禁止临时监听，测试以授权本地测试权限重跑；不改变生产检查。

参考一手资料：[RFC 9309](https://www.rfc-editor.org/rfc/rfc9309.html)、[Go net/http](https://pkg.go.dev/net/http)、[x/net/html](https://pkg.go.dev/golang.org/x/net/html)。未部署、未实际桌面 MCP 验收。
