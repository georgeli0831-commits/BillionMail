# 生产宿主转发规则（候选，未应用）

2026-11-30。**只有源码和离线测试，没有在任何主机上应用。** 应用前要经 root 交叉审，主机操作另批。

## 为什么需要

lean HOST_ONLY 宿主规则把 forward 整个丢弃，output 只允许 SSH 回包和必要的 ND。production-v1 的容器流量在宿主上属于转发，所以照原样套用，生产 profile 跑不起来。但也不能为了连通而整体放宽。

本候选替换 lean 的 forward 链，并在 lean 的 input/output 链头部插入 IPv6 邻居发现（ND）控制面和 PMTU 错误规则。三件事放在同一个 nft 事务里完成（`host_rules.transaction`）。nftables 里同一个 hook 上任何一条 drop 都是最终结果，另开一张表放行不会生效，所以 ND 必须插在 lean 的容器总丢弃规则前面。

**更正（2026-11-30 交叉审 High）：** 上一版要求 lean 的 input/output “原样不变”，这在双栈生产里不成立。邻居缓存是冷的时候，broker/connector 去 IPv6 网关要先发 NS，宿主再回 NA。这两步分别被 lean input 的容器总丢弃和 output 的 lo/WAN 限制挡住，只放开 forward 弥补不了。已有缓存时能通，不能算生命周期验收。现在只放开必要的 ND 控制面，业务层的要求不变：容器到宿主的 TCP/UDP 仍然一律丢弃，root 仍然不能主动出站。Docker 自己的表也不改：一个包必须同时被 Docker 的链和我们的链放行。

### 插入 lean input/output 的规则（只有 IPv6 WAN 时才有 ND；只作用于 broker-egress、tunnel-egress 两个桥）

| 链 | 内容 | 精确条件 |
| --- | --- | --- |
| input | 容器解析网关 NS | 入口=该桥；源=容器出口地址或 fe80::/64（容器链路本地地址随机，只能限前缀）；目的=网关的请求节点组播或网关本身；hop limit 255；code 0；target=该桥网关 |
| input | 容器回答宿主的 NA | 源=容器出口地址；目的=网关或宿主在该桥上的链路本地地址（bind 实读）；target=容器地址 |
| output | 宿主回答的 NA | 源=网关；目的=容器地址或 fe80::/64；target=网关 |
| output | 宿主解析容器的 NS | 源=网关或宿主链路本地地址；目的=容器的请求节点组播或容器地址；target=容器地址 |
| output | 宿主自己发的 PMTU 错误 | 出口=该桥；IPv4 只有 frag-needed，IPv6 只有 packet-too-big；`ct state related ct direction reply`，并且主连接的原始元组（源、目的、协议、目的端口）必须和 forward 的 ICMP 错误规则用同一份允许流清单（`flows()`）逐项一致：broker→公网 443、connector→边缘 7844、两者→解析器 53（仅 IPv4），IPv6 没有 DNS |

不放行：DAD（源为 ::）、RS/RA、MLD、重定向、ICMP echo，以及任何 TCP/UDP。isolated 桥上没有宿主 ND，容器之间不需要经过宿主。

## 放行的流量（其他一律计数后丢弃，SMTP 25/465/587/2525 单独计数）

| 桥 | 方向 | 精确条件 |
| --- | --- | --- |
| isolated → isolated | core → Redis | core 双栈地址 → Redis:6379 |
| isolated → isolated | core → broker | core → broker:8088 |
| isolated → isolated | connector → core | connector → core:443 |
| broker-egress → WAN | broker 出站 | broker 出口地址 → 非内网地址:443；→ 固定解析器:53 (udp/tcp) |
| broker-egress → WAN | 阿里邮箱，默认关闭 | 仅 broker 出口 IPv4 到经审核的 SMTP IPv4 清单的 TCP 465 或 IMAP IPv4 清单的 TCP 993 |
| tunnel-egress → WAN | connector 出站 | connector 出口地址 → 审核过的边缘地址:7844；→ 固定解析器:53 |

每条都有对应的回包规则，用同一组地址和端口，加 `ct direction reply` 匹配，没有笼统的 `established` 放行。isolated 桥不能到 WAN。

### 阿里邮箱连接验证及只读同步

默认关闭时，宿主和三个容器命名空间的规则均保持原样。启用时，宿主渲染配置、broker-guard 和 broker 三者需使用相同的四个值。

- `BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED=true`
- `BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED=true`
- `ALIMAIL_SMTP_IPV4` 对应 `smtp.qiye.aliyun.com`。只接受 1 至 16 个以逗号分隔的准确公网 IPv4 地址。
- `ALIMAIL_IMAP_IPV4` 对应 `imap.qiye.aliyun.com`，格式同上。两份名单分别校验，不能互相代替。

代理仅在实时解析结果与对应清单有交集时连接，地址变动时先重新核对。生产入口默认仅允许专用密钥签名的认证和同步路径。另行批准的 [Amanda 直发](../../../docs/okwhip/AMANDA-DEPLOY.md)可增加独立签名的阿里投递路径，复用原 SMTP 清单。始终不注册 Gmail。代理不解密流量，应用层在验证证书后限制允许的协议命令。

宿主 `parts(config)` 输出的 `broker_alimail` 计数器及两组精确规则必须一起集成。规则位于全局 SMTP 丢弃之前。ICMP 和 PMTU 沿用 `flows()` 对同一 IPv4 元组的校验。撤销时将两个开关都关闭，清空两个地址清单，并同步恢复宿主及代理两层策略。可在离线测试环境执行 `qa/production-profile/test_alimail_egress.py` 验证开关、地址和端口隔离及 nft 语法。

同桥 ND（只有 `bridge-nf-call-ip6tables=1` 时才会经过宿主 forward）：按三对生产端点（core↔Redis、core↔broker、connector↔core）各补两个方向的 NS/NA，条件同上（hop limit 255、code 0、target 是对端的精确地址），不包括内部网关和其他地址。

ICMP 错误：只放行回到容器方向的 IPv4 destination-unreachable（含 frag-needed），以及 IPv6 destination-unreachable、packet-too-big。必须是 `ct state related ct direction reply`，并且用 `ct original` 绑定主连接：源=容器出口地址，目的=该流允许的目标（公网 443 / 边缘 / 解析器），协议和目的端口一致。不允许 time-exceeded 和 parameter-problem，这些 TCP/DNS 流不需要。没有笼统的 related 放行。

## 绑定（`bind.py`，只读）

- 三个桥：按 `okwhip-production_<role>` 读取，必须带本状态的 owner/profile 标签，驱动是 bridge，没有 Options，internal 标志正确，开了 IPv6，IPAM 与 state 完全一致。桥名只能是 Docker 默认的 `br-<id12>`，并且 `/sys/class/net/<名>/bridge` 存在。
- WAN：每个地址族只能有一条默认路由，取它的设备名；没有 IPv4 默认路由就拒绝。
- 同时记录 `bridge-nf-call-iptables` 和 `bridge-nf-call-ip6tables` 的值，因为同一个桥内的 IPv4/IPv6 流量只有在对应开关为 1 时才经过宿主的 forward。两族实际走哪条路径要和这两个值一起记录。
- 两个出口桥上必须有 IPv6 网关地址；宿主在桥上的链路本地地址如果恰好一个就读出来用于精确规则，没有就不写，多于一个就拒绝。
- 记录各桥和 WAN 的 MTU。
- 不猜接口名，不写任何东西。

## 验收方案（应用前在主机上全新读取并绑定，由 root 执行）

1. 读取 Docker 29 初始化后的现状并记录：`nft list ruleset`、`iptables-save` 和 `ip6tables-save`（含 nat 表的 MASQUERADE）、`sysctl net.ipv4.ip_forward`、`net.ipv6.conf.all.forwarding`、`bridge-nf-call-iptables`、RA 设置（`accept_ra`）。只记录，不改。
2. 运行 `bind.py`，用 `host_rules.transaction(config, lean)` 生成事务（lean 的 table 和三条链名作为参数），连同 lean 一起用 `nft -c` 检查；然后一次性应用：清空并删除 lean forward 链，在 lean input/output 头部插入 ND/PMTU 规则，加入本表。宿主集成由 root 另审。
3. 正例（各自对应的计数器增长）：core→Redis、core→broker、connector→core:443、broker→公网 443、broker DNS、connector→边缘 7844、connector DNS。
4. 负例（drop_smtp 或 drop_other 增长）：
   - 从三个桥各自发起到 25/465/587/2525
   - broker 发到 80 或 8443
   - connector 发到边缘 443 或非边缘的 7844
   - core 或 Redis 发到 WAN
   - isolated 发到 WAN
   - 发到解析器以外的 53
   - 发到宿主网关或 SSH
   - 外部主动连到容器
5. ND 生命周期（先清空宿主和容器的邻居缓存）：broker 和 connector 都要用 IPv6 建立新连接成功，IPv4 也成功；宿主上 SSH 等业务端口对容器仍然不通。负例：hop limit 254、code 1、target 不是网关、用另一个桥的网关作 target、从另一个桥发、目的不是请求节点组播，这些 NS 都不能命中插入的规则，lean 的丢弃计数增长。
6. 同桥 ND（`bridge-nf-call-ip6tables=1`）：冷缓存下 core→Redis IPv6 成功；非生产地址、非允许方向失败，drop_other 增长。
7. PMTU：WAN MTU 比桥小，路径上还有更小的链路时，broker 443 和 connector 7844 的大数据量 IPv4/IPv6 传输都能完成，icmp_error 和宿主 output 的 PMTU 计数增长；去掉这些规则后会卡住（黑洞）。
8. 旧连接：先建一条将被禁止的长连接，再换上规则，确认它断开且丢弃计数增长。
9. 生命周期：Docker 重启、网络重建（桥 ID 改变）后，旧绑定失效，必须重新绑定再应用。旧规则不能放行新桥（规则写死桥名，新桥不匹配，等于失败关闭）。

119 项命名空间矩阵只证明容器内的规则，不能当作宿主验收。

`qa/production-profile/test_host_lab.py` 用网络命名空间搭了一个模拟宿主：三个桥、WAN 路由器、一台服务器，以及形状和 lean 一致的模拟表。它在真实内核上跑第 5–7 步，还会复现这次 High：只放开 forward 时，冷缓存 IPv6 失败。这个实验不包含 Docker，也不能替代第 1–9 步在真实主机上的验收。需要 root、IPv6、br_netfilter，条件不满足时自动跳过。

## 测试

```sh
python3 -I -m unittest discover -s qa/production-profile -p 'test_*.py' -v
```
