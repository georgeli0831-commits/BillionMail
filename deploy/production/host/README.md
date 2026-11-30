# 生产宿主转发规则（候选，未应用）

2026-11-30。**只有源码和离线测试，没有在任何主机上应用。** 应用前要经 root 交叉审，主机操作另批。

## 为什么需要

lean HOST_ONLY 宿主规则把 forward 整个丢弃，output 只允许 SSH 回包和必要的 ND。production-v1 的容器流量在宿主上属于转发，所以照原样套用，生产 profile 跑不起来。但也不能为了连通而整体放宽。

本候选只描述**转发**，并且要整体替换 lean 的 forward 链。nftables 里同一个 hook 上任何一条 drop 都是最终结果，另开一张表放行不会生效。lean 的 input/output 规则保持原审不变：只开 SSH 密钥入口，root 不能主动出站，容器到宿主一律先丢弃。Docker 自己的表也不改：一个包必须同时被 Docker 的链和本链放行。

## 放行的流量（其他一律计数后丢弃，SMTP 25/465/587/2525 单独计数）

| 桥 | 方向 | 精确条件 |
| --- | --- | --- |
| isolated → isolated | core → Redis | core 双栈地址 → Redis:6379 |
| isolated → isolated | core → broker | core → broker:8088 |
| isolated → isolated | connector → core | connector → core:443 |
| broker-egress → WAN | broker 出站 | broker 出口地址 → 非内网地址:443；→ 固定解析器:53 (udp/tcp) |
| tunnel-egress → WAN | connector 出站 | connector 出口地址 → 审核过的边缘地址:7844；→ 固定解析器:53 |

每条都有对应的回包规则，用同一组地址和端口，加 `ct direction reply` 匹配，没有笼统的 `established` 放行。isolated 桥不能到 WAN。

## 绑定（`bind.py`，只读）

- 三个桥：按 `okwhip-production_<role>` 读取，必须带本状态的 owner/profile 标签，驱动是 bridge，没有 Options，internal 标志正确，开了 IPv6，IPAM 与 state 完全一致。桥名只能是 Docker 默认的 `br-<id12>`，并且 `/sys/class/net/<名>/bridge` 存在。
- WAN：每个地址族只能有一条默认路由，取它的设备名；没有 IPv4 默认路由就拒绝。
- 同时记录 `bridge-nf-call-iptables` 的值，因为同一个桥内的流量只有在 br_netfilter 打开时才经过宿主的 forward。
- 不猜接口名，不写任何东西。

## 验收方案（应用前在主机上全新读取并绑定，由 root 执行）

1. 读取 Docker 29 初始化后的现状并记录：`nft list ruleset`、`iptables-save` 和 `ip6tables-save`（含 nat 表的 MASQUERADE）、`sysctl net.ipv4.ip_forward`、`net.ipv6.conf.all.forwarding`、`bridge-nf-call-iptables`、RA 设置（`accept_ra`）。只记录，不改。
2. 运行 `bind.py`，把 `host_rules.py` 生成的规则用 `nft -c` 检查；然后在**同一个 nft 事务**里删除 lean 的 forward 链，并加入本表（这一步要改 lean 源码，root 另审）。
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
5. 旧连接：先建一条将被禁止的长连接，再换上规则，确认它断开且丢弃计数增长。
6. 生命周期：Docker 重启、网络重建（桥 ID 改变）后，旧绑定失效，必须重新绑定再应用。旧规则不能放行新桥（规则写死桥名，新桥不匹配，等于失败关闭）。

119 项命名空间矩阵只证明容器内的规则，不能当作宿主验收。

## 测试

```sh
python3 -I -m unittest discover -s qa/production-profile -p 'test_*.py' -v
```
