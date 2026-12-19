# 统一登录（2026-11-30）

一个后台账号、一套会话、三种可选入口。原版中文登录页样式保留，同一页上是“账号或邮箱 + 密码”，下面列出 Google 与 Cloudflare Access 入口。未配置的入口显示为禁用并标“尚未配置”，不会自动跳转。

## 行为

| 入口 | 成功后 | 失败或未配置 |
| --- | --- | --- |
| 账号或邮箱 + 密码 | 原版 JWT/refresh 会话，验证码与失败次数限制不变 | 原版错误提示 |
| Google（OIDC 授权码 + PKCE S256 + state + nonce） | 60 秒一次性票据（绑定同一浏览器 HttpOnly cookie）→ 同一会话 | 回登录页并显示原因 |
| Cloudflare Access（顶层导航到受保护路径） | 同上 | 同上 |

- 三种入口都调用 `rbac.IssueSession`，签发相同的 access/refresh 令牌和角色，权限与发信边界不变。第三方登录还要求账号状态为启用。
- 邮箱登录：先按原版精确匹配用户名；未命中且像邮箱时，按小写精确匹配邮箱，只在恰好一个账号匹配时登录。
- 第三方身份只认 (provider, issuer, sub) 的显式绑定，存于 `okwhip_auth_identities`。不按邮箱自动匹配，不自动注册，`email_verified` 不能替代绑定。一个 sub 只能绑一个账号，一个账号每种 provider 只绑一个。
- 绑定或解绑必须由已登录的管理员在“设置 → 账号安全”重新输入当前密码。每账号 5 分钟内最多 5 次尝试，名额在校验前原子预扣（单个 Redis Lua 脚本：INCR，首次或无 TTL 时 PEXPIRE；后续尝试不延长固定窗口，无 TTL 旧计数在一个窗口内自愈），并发错误密码也不能超出。
- 绑定分两段：Google 回调或 Access 受保护路径只验证第三方身份并签发 10 分钟的一次性绑定票据（绑定发起账号和浏览器 cookie），此时不写库；账号安全页再带当前 JWT 提交。提交时要求票据属于当前会话账号、同一浏览器，并从数据库实时确认该账号仍启用且仍是管理员。中途退出、切换账号、被降权或停用都会被拒绝，且不落库。
- 登录邮箱：账号安全页可以查看和设置当前账号的登录邮箱，要复核当前密码。邮箱规范化为小写，不能与其他账号的邮箱（不区分大小写）或用户名相同，写入在事务级 advisory lock 下检查并更新，只改当前账号。用户名登录不受影响，也不会触发任何第三方绑定。
- 票据不放会话令牌：回调只带一次性登录票据或绑定票据，`index.html` 在加载任何其他资源前用 `replaceState` 把它们从地址栏移除，只留在内存里；兑换时还要同一浏览器的 cookie，单凭 URL 在另一浏览器无法兑换。
- 认证相关响应均为 `Cache-Control: no-store`、`Referrer-Policy: no-referrer`；页面加了 `<meta name="referrer" content="no-referrer">`。访问日志对 `/login`、`/settings/account-security`、Google 回调、Access 路径去掉查询串、Referer 和 Access 断言头。
- 签发会话的 POST 必须是 JSON、带 `X-Okwhip-Login: 1`，并通过 Origin/Sec-Fetch-Site 同源检查（API 组的 CORS 中间件会回显 Origin，所以这里单独拦）。

## 令牌校验

- 只接受 RS256，必须有 exp、iat，aud 精确匹配，60 秒时钟偏差。
- Google：issuer 为 `https://accounts.google.com` 或 `accounts.google.com`，aud 为配置的 client_id，nonce 必须与本次 state 记录一致。
- Access：issuer 为 `https://<team>.cloudflareaccess.com`，aud 包含配置的 AUD，必须是用户（app）断言并有 email；服务令牌不能登录。
- JWKS 地址固定：Google 用 `https://www.googleapis.com/oauth2/v3/certs`，Access 用已配置 team 的 `/cdn-cgi/access/certs`。令牌头里的 jku/x5u 一律忽略。公钥不写死，缓存 10 分钟。每个 JWKS 地址每分钟最多请求一次：名额在发请求前加锁预占，并发请求合并为一次，失败也进入冷却；冷却期间已缓存的有效公钥照常可用，因此既能接住密钥轮换，也不会被伪造 kid 刷请求。

## Cloudflare Access 应用路径规则

只保护两条路径，不要把整个主机名放到 Access 后面：

- `/api/okwhip/auth/cf/login`
- `/api/okwhip/auth/cf/bind`

两条都是浏览器顶层导航（按钮或 `window.location`），没有 XHR，所以没有 Access 会话时由边缘把浏览器带到身份提供方，不受 CORS 影响。登录页不会自动尝试 Access，用户点一次按钮：已有 Access 会话就直接进入后台，没有就先完成 Access 登录再回来，不再要求应用密码。其余后台 API 仍由应用 JWT 保护，Access 不会替代或放宽应用认证。主控制台本身继续按既定方案走 Tunnel。

生产 profile（[deploy/production](../../deploy/production/README.md)）按此执行：整个主机名只经 Tunnel 到达，connector 不做 Access 校验，`check_remote.py` 拒绝任何覆盖整机或其他路径的 Access 应用。公开后登录失败计数改为只信 connector 转来的 `Cf-Connecting-Ip`（`BILLIONMAIL_OKWHIP_TRUSTED_PROXY_IPS`），访客自带的 `X-Forwarded-For` 等头会被删除。

## 配置（业主在后台填写，或由部署配置提供；都不进源码）

2026-12-01 起，生产 profile 不再把可选登录永久关死。默认仍是“尚未配置、未启用”；业主在 **设置 → 账号安全 → 登录方式配置（管理员）** 填写并打开开关后才生效：

| 字段 | 说明 |
| --- | --- |
| Google Client ID | 必须以 `.apps.googleusercontent.com` 结尾 |
| Google Client Secret | 只写不读：用本机主密钥（`BILLIONMAIL_AI_MASTER_KEY_FILE`，与 AI 供应商密钥同一套 AES-GCM）加密后存 `conf/supplier/.okwhip-sso.json`（0600、目录不对组和其他用户开放、O_NOFOLLOW 读取、原子写入）。任何读接口只返回 `has_secret`。留空表示不改；换 Client ID 而不填新 Secret 会清掉旧 Secret |
| Access 团队域名 | `<team>.cloudflareaccess.com` |
| Access AUD | 64 位十六进制 |
| 共用名单 | 兼容旧配置，每行一个邮箱或 `@域名`，最多 50 条。留空仅检查绑定。 |
| 分别指定邮箱 | Google 与 Cloudflare Access 各限一个完整邮箱。填写至少一个，留空的一方禁止新绑定和新登录。 |

### 单人管理的配置顺序

1. 先确认密码入口能用，保留现有管理员会话。在「账号安全」选择「分别指定邮箱」，只在已核实身份的一栏填入完整地址。Cloudflare 管理控制台账号和 Access 身份需要分别核实。两种入口可以指定同一个邮箱。
2. 核对弹窗中的两项限制并用当前管理员密码保存。保存名单不会开通第三方服务或自动绑定。Google 须返回已验证邮箱。两种入口仍需要管理员在同一浏览器完成身份绑定，后台按提供方、签发者和用户标识识别账号。
3. 分别验证两个入口和错误账号的拒绝结果，保留密码登录。修改名单后，尚未兑换的登录或绑定票据会在名单不匹配时失效，需重新开始。旧版本签发的临时票据也需重新申请。已登录会话不会因此被强制退出。

底层沿用 `allowed_emails`，示例为 `["google:owner@example.org","cloudflare_access:access@example.org"]`。仅允许上述两个前缀，同一提供方不得出现两次，不支持域名通配，也不能掺入共用条目。旧配置不自动迁移。上线后需要管理员明确选择模式，旧版网页应先刷新。

Google 的授权回调地址为 `<PUBLIC_URL>/api/okwhip/auth/google/callback`。Access 需要同时保护 `<PUBLIC_URL>/api/okwhip/auth/cf/login` 和 `<PUBLIC_URL>/api/okwhip/auth/cf/bind`。保存需要管理员实时身份、严格同源 JSON（`X-Okwhip-Login: 1`）和当前密码。保存只写配置，不联系 Google 或 Cloudflare。缺项时不能打开开关。配置文件损坏、权限过宽或读不到时，两个入口都按未启用处理，允许名单检查失败即拒绝。

部署配置仍然有效且优先：设置了下列任一变量，该入口就只看部署值（页面显示“由部署配置提供”，后台表单对它只读），部署值不完整则该入口不启用，不会悄悄退回后台保存的值。

| 变量 | 说明 |
| --- | --- |
| `BILLIONMAIL_OKWHIP_PUBLIC_URL` | 控制台浏览器地址，必须是 https，或本地 `http://127.0.0.1:端口`（两种来源都需要） |
| `BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID` | Google OAuth Web 客户端 ID |
| `BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE` | 客户端密钥文件路径，必须是普通文件且权限不对组和其他用户开放（0600/0400） |
| `BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN` | `<team>.cloudflareaccess.com` |
| `BILLIONMAIL_OKWHIP_ACCESS_AUD` | Access 应用的 AUD 标签（64 位十六进制） |

任一项缺失或格式不对，该入口即为“尚未配置”，接口返回明确错误，不会伪造成功。所有入口登录成功后都进入与密码登录相同的共享工作台会话（见 [WORKSPACE-LOGIN.md](WORKSPACE-LOGIN.md)），建立失败则撤销刚签发的 token 并报错。

本地功能模式下，出网走 broker 新增的 `auth` 用途，只放行三条：Google token 的 POST（表单字段逐一校验）、Google JWKS 的 GET、`<team>.cloudflareaccess.com/cdn-cgi/access/certs` 的 GET。

## 测试（全部是隔离夹具，不是真实 Google 或 Access 验收）

- `core/internal/service/okwhip/sso`：生成的 RSA 密钥、本地 TLS 夹具、临时 PostgreSQL schema、真实 Redis 一次性存储。覆盖绑定后登录，以及以下负例：未绑定或同邮箱未绑定、state 重用、state 过期、换浏览器、PKCE 不匹配；nonce、aud、iss 错误，过期，缺 exp/iat，iat 在未来，alg none，HS256 冒用公钥，未知 kid，正确 kid 配错误密钥；jku/x5u 自选密钥；未知 kid 刷新限频与轮换生效；Access 错 aud/iss、过期、nbf 未到、服务令牌、无 email、伪造签名；一 sub 绑两账号、一账号绑两个同类身份；解绑后不能登录；票据跨浏览器、重用、过期；未配置时如实禁用；密钥文件权限过宽、不安全的 PUBLIC_URL 和 team 域被拒。
- 并发与权限补充（审查后）：12 个并发未知 kid 只发 1 次 JWKS 请求；连续 5 轮失败总共只多 1 次请求，冷却到期后重试一次，缓存公钥在故障期间可用；40 个并发错误密码只执行 5 次密码校验（内存）、30 个并发对真实 Redis 也只 5 次且窗口 TTL 正确；绑定提交在切换账号、未登录、降权或停用、换浏览器、未知票据时均拒绝且不落库，票据不可重用。
- `core/internal/service/rbac`：refresh 令牌不能调用业务 API；refresh 端点仍能用 refresh 换新令牌；access 和旧的长期 API 令牌照常可用；用户名/邮箱登录、重复邮箱拒绝；登录邮箱设置（规范化、与他人邮箱或用户名冲突拒绝、停用账号拒绝、两个账号并发抢同一邮箱只成功一个）；改绑前的当前密码校验（错误、空、停用、不存在的账号都拒绝）。
- `core/internal/controller/middleware`：真实框架访问日志里不出现 code、state、票据、Referer 和 Access 断言。
- `core/internal/service/okwhip/routes`：新增 12 条路由，其中 6 条公开入口各自校验凭证，6 条需要应用 JWT（绑定类还要实时管理员身份）。
- `deploy/local-ai/broker/test_auth_operations.py`：broker auth 用途的放行与拒绝。
- `core/frontend/qa/unified-login.test.mjs`：地址栏票据被移除且只用一次；签发会话的请求带登录头；绑定和解绑请求带当前密码；未配置入口禁用并标注；配置表单 Secret 只写不回填、留空不改、可删除，默认关闭。
- 2026-12-01 配置与生产开启：`sso/settings_test.go` 覆盖生产 profile 初始未配置但可开启、缺项不能启用、半途失败不落盘、Secret 加密且文件和读接口里都没有明文或密文、留空保留、换 Client ID 清 Secret、删除 Secret 后停用、格式错误拒绝、部署值优先且不回退、文件权限过宽或目录可写时 fail closed、用后台保存的配置走完 Google 绑定/回调/兑换和 Access 绑定/登录、允许名单对两个入口都生效（未验证邮箱、后缀仿冒、名单外均拒）。`controller/okwhip_auth/workspace_test.go` 用真实 GF 服务器、文件 session、PG、Redis 覆盖：第三方登录最后一步进入同一共享会话（固定 id 被替换、inspect 不泄露 token）、restore 轮换、logout 后 token 失效、Redis 写入失败时整次登录失败且不返回 token、不设 cookie；配置接口未登录/非管理员/错误密码/表单提交/外来 Origin/缺头全部拒绝，读写都不出现 Secret。
