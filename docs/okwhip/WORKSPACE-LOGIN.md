# 统一密码登录（console 与 N2O 后台共享会话）

Okwhip 修改，2026-12-01。业主只用一个地址 `https://console.okwhipwholesale.com`、一种账号密码、登录一次。生产 profile（`BILLIONMAIL_OKWHIP_DEPLOY_PROFILE=production-v1`）自动启用，不需要新增配置或密钥。2026-12-01 起共享会话与“只允许密码”脱钩：业主在后台配置并启用的 Google / Cloudflare Access 登录也进入同一个会话，单一入口和共用 cookie 不变（配置见 [UNIFIED-LOGIN.md](UNIFIED-LOGIN.md)）。

## Cookie
- `billion_mail`：原 GF session，host-only、HttpOnly、Secure、Lax，不变。
- 密码登录成功：先用 crypto/rand 的 64 位小写十六进制 id `RegenerateId(true)`（GF 默认 id 熵不足），session 里存账号、access、refresh；另发 `okwhip_workspace_sid=<同一 id>; Domain=<console 主机的上级域>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=<refresh 有效期>`。
- GF session 不绑定 UA/IP。

## 接口（精确注册在 JWT/RBAC 组外，各自验 session；模式关闭时 404）
| 路径 | 调用方 | 要求 | 成功 |
|---|---|---|---|
| `POST /api/okwhip/auth/workspace/inspect` | N2O 后台服务器 | 无 Origin、无 Sec-Fetch-*；恰好一个 `billion_mail=<64hex>` cookie；无 header 形式 session | 200 `data:{account_id,username,expires_at}`，绝不返回 token |
| `POST /api/okwhip/auth/workspace/restore` | console 前端 | Origin 等于 PUBLIC_URL、JSON、`X-Okwhip-Login: 1` | 200 data 与 `/api/login` 相同；旧 refresh 与 access 拉黑，cookie 续期 |
| `POST /api/okwhip/auth/workspace/logout` | N2O 后台服务器 | 同 inspect | 200 `data:{logged_out:true}`，清 workspace cookie |

inspect 只认 session 里 sub=access_token、ApiToken=false、未过期、Redis 未拉黑、账号 status=1 且有效 admin 角色的 token。没有会话/校验失败 401，带 Origin 403，存储或撤销失败 503。logout（含原 `/api/logout`）撤销失败返回 503 且保留 session，不假称成功。

## 并发
GF 文件 session 只在请求结束时把该请求的副本整体写回，所以跨请求的状态放在 Redis：
- restore 用 `SET <拉黑键> NX` 原子消费 refresh，同一 session 并发 restore 只有一个拿到新 token。
- 每个 session id 签发过的 token（登录、restore、refresh）都记在 `OKWHIP_WORKSPACE_ISSUED:<sid>`。logout 先写 `OKWHIP_WORKSPACE_ENDED:<sid>`，再撤销清单里全部 token；restore 记录新 token 后再查结束标记，命中就撤销自己。所以无论怎样交错，logout 后不会剩有效 token，被并发请求写回的 session 也因结束标记不能再用。
- 旧路径同样受管：签发记录是 `jti→过期时间` 的哈希，refresh token 另有 `OKWHIP_WORKSPACE_REFRESH:<jti>` 指回 sid。原 `/api/refresh-token` 遇到属于工作台 session 的 refresh：先查结束标记，再 NX 原子消费，新 token 记在同一 sid 下并复查结束标记，命中就撤销新 token；生产 profile 下缺映射或映射被逐出的 refresh 一律拒绝，非生产保持原行为。记录新 token 或写 session 失败时返回 HTTP 503（code 503），并撤销这对未交付的 token。
- inspect 只认本 sid 签发清单里的 access jti、restore 只认清单里的 refresh jti。原 JWT 中间件把任意有效 access 写进 SignedToken，也不会被当成这个 session 的身份。
- 权威判定在 Redis（结束标记 + 签发清单 + 拉黑），不靠文件 session 快照：并发旧请求在 HTTP Close 时把旧快照写回，inspect/restore/refresh 仍然拒绝。

## 前端
- 生产 SafePath 失效：裸 console 和 `/login` 直接可开；原 JWT/RBAC/限流/验证码不变。Google 与 Access 入口默认“尚未配置”，业主在后台配置并启用后才出现可点的按钮。
- `/login` 先调 restore，能恢复就不问密码。`return_to` 只接受 `^/admin(/[A-Za-z0-9_-]+)*/?$`，拼到编译时 `BILLIONMAIL_ADMIN_RETURN_URL` 的源上；带 return_to 时总以服务器会话为准，避免本地旧 token 造成循环跳转。
- 登录日志不再记录 token，只记 account_id/method/success。

## 测试
`UM_TEST_POSTGRES=true BM1_TEST_REDIS=true go test ./internal/controller/rbac/ -run TestWorkspace`（PG 25439、Redis 26389）：固定 id 被替换、inspect 不泄露 token、重复/伪造/header/格式错误/浏览器来源拒绝、refresh 与 API token 不算 access、过期 access 拒绝、restore 轮换、停用与去 admin 失效、存储失败 503、撤销失败 logout 503 且会话保留、双向退出后 token 失效、非生产 404；8 个并发 restore 只成功 1 个；restore 在签发后、记录后、最终检查后三个点暂停时插入 logout，均不留有效 token 和可用 session；`TestWorkspaceLegacyPaths`/`TestWorkspaceLogoutDuringLegacyRefresh` 覆盖旧 refresh 并发只成功 1 次、新 token 随 logout 撤销、logout 后旧 refresh 拒绝、refresh 与 logout 竞争不留 token、外来 SignedToken 拒绝、logout 后写回旧快照仍拒绝；`TestWorkspaceLegacyRefreshStrict` 覆盖缺映射/未绑定 refresh 拒绝、存储失败 503、记录失败 503 且新 token 已撤销。前端 `qa/admin-return.test.mjs` 覆盖 return_to 白名单。

**本 PR 改了前端源码，未重建已提交的 `core/public/dist`；本次 normal build 必须重新构建前端。**

## 控制台退出
- `workspace/logout` 同时接受服务端调用（Pages）和严格同源 JSON（Origin=控制台、Sec-Fetch-Site 空或 same-origin、application/json、`X-Okwhip-Login: 1`）。
- 控制台退出先走这条只靠 session cookie 的路径，不依赖可能已被另一标签页轮换掉的 Bearer。404（非生产）才走原 `/api/logout`；503 或网络失败提示"未能确认已退出"，不清本地登录、不跳转。
- `TestWorkspaceConsoleLogoutWithStaleBearer`：另一标签页 restore 后，旧 Bearer 的 `/api/logout` 被拦；外来 Origin、缺头、cross-site 均 403 且会话保留；同源退出后两代 token 全失效、cookie 清除，restore/inspect 均 401。

