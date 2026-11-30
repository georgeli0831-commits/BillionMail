# 隔离控制台候选运行手册

本地候选，未部署。主机控制台救援尚未核验前，不执行服务器防火墙、升级、重启或邮件系统部署。原版完整邮件栈与中文页面保留；下面是单独的禁发启动方式。

## 边界

- `deploy/console/compose.yaml` 只含 core、guard、PostgreSQL、Redis，无 Postfix、Dovecot、Rspamd、Roundcube、旧邮件队列卷或公网端口。
- core 共享 guard 的独立网络命名空间，根目录只读、drop ALL，仅保留绑定低端口能力；无 Docker socket、NET_ADMIN 或 NET_RAW。PG 无 IP 网络，通过原 Unix socket 路径访问；Redis 仅允许精确双栈地址的 6379。
- guard 仅在自己的容器命名空间安装 nft 规则；启动前生成规则语义摘要与命名空间标记。core 在健康检查与标记校验后直接执行 Go 二进制，不执行 `core.sh`、supervisor 或 fail2ban。
- 出站不是通用 established 放行：仅允许指定 Redis 流及 HTTP 回复，IPv4/IPv6 其他 TCP/UDP 与转发默认拒绝，包括 25、465、587、2525、443、高端口、Docker DNS 与宿主网关。没有外部 AI、搜索、WhatsApp API 或 cloudflared 出站例外。

## 准备与检查

在批准的目标上，先取得与源代码收据匹配、已经审查的 **linux/amd64** core/guard 及官方 PG/Redis 镜像。使用本地已存在的 `repository@sha256:...`；启动器拒绝标签、隐式拉取、非 amd64、额外参数/overlay、远端 Docker 端点、host/context 冲突和非预期 Compose 结构。

复制 `deploy/console/runtime.env.example` 到本机的私有绝对路径，权限 0600，替换所有占位值。数据库、Redis、初始管理员密码须不同，使用随机 base64url/hex 值；不要把私有 env、真实凭据、配置渲染全文或容器 Env 输出到 PR/日志。验证文件不包含 SMTP 凭据。

```sh
python3 deploy/console/launch.py validate /absolute/private/runtime.env
# 仅在目标部署获批、救援渠道可用且固定源码/镜像验收后：
python3 deploy/console/launch.py up /absolute/private/runtime.env
```

`validate` 会读取本地 Docker 元数据和检查子网冲突，不启动服务。`up` 使用同一个被冻结的本地 Unix 端点。不得拼接原版 compose；此文件是独立启动定义。不要为处理页面报错而挂入 Docker socket 或开放全网 443。

首次自签证书使用配置主机名、loopback 与本机接口离线生成；新私钥0600、叶RSA2048，已有完整证书对保持不变。公网IP发现直接返回不可用，设置页显示 unknown；手动DNS黑名单扫描明确拒绝，不把断网解析错误当作未上黑名单。

没有公网端口，因此此阶段没有可对外使用的控制台地址。Tunnel/Access、域名与访问认证需要另行审查、固定镜像和出站测试；不得把未配置的 Tunnel 当成已上线。

## 验收与限制

本地网络 fixture 有 14 项双栈连通正对照和同一接收器的 14 项拒绝对照，另外覆盖既有流、宿主网关独立丢弃计数、Docker DNS、Redis/HTTP 正例、错误 marker/flag、规则篡改和原子恢复。启动器 9 组测试通过。转发规则已检查，未构造独立路由转发正例；不要扩大证据范围。

Go 应用测试另行覆盖原 API、任务、测试邮件、订阅可选通知、告警、Docker 工厂、SMTP 已连接/认证/重连/DATA 边界与 pending 状态。SMTP 已成功或结果不确定的 DATA 不会重新归类为 pending。配置为禁发时，原 SMTP 测试与邮件服务入口应说明不可用。

最终本地镜像首次启动、HTTPS真实登录、原index及静态资源、9个禁用入口与guard生命周期已通过，见[B2验收](B2-VALIDATION.md)。这是API/静态资源验收，不是生产访问、浏览器视觉或真实提供方验收。guard停止时Docker实际移除eth0与非lo路由：同namespace inode、4个ENETUNREACH和仍匹配的nft语义快照证明无网络回退；不把此时零DROP增量描述为命中规则。独立14项正/负内核矩阵另保留。邮件 daemon 不运行，因此不能宣称实际队列全部 deferred，或已经验证正在运行的所有 Postfix transport。启用真实发信仍被 [部署手册 B1/B2](DEPLOYMENT-RUNBOOK.md) 阻断。


## 原版外联清点

| 入口 | 隔离时行为/限制 |
| --- | --- |
| 启动证书、公网IP、设置/域名页IP字段 | 候选修复后离线生成或快速 unknown，不查询公网。 |
| 版本接口 | 本地配置读取；外部发布页面仅是点击链接。 |
| CDN自动抓取、遥测、DNS预热、黑名单与邮件维护 | 原维护 timer 总入口直接返回，不启动。 |
| 原版CDN上传/删除/网页抓取 | 手动历史功能未接通；原代码总超时分别60/60/360或120秒，无本地无限重试。 |
| 已配置模型列表/连接测试 | 原列表单次15秒；测试HEAD3秒后GET15秒。未提供可用broker前不配置真实提供方，不当作已联通AI。 |
| 反向代理连通测试 | 原5秒单次HTTP调用，内核仍拒绝外部连接。 |
| 手动DNS黑名单扫描 | 候选模式快速说明不可用；不启动原版144条串行扫描。 |

数据库/Redis初始化各有最多10次重试、间隔5秒；core真实HTTP健康检查避免把仅running当作已就绪。历史概览把不可用队列统计显示为0，这不是队列为空或邮件安全的证据；邮件服务未启用的状态须结合明确提示判断。不能以这些限制作为放宽DNS、443或Docker权限的理由。
