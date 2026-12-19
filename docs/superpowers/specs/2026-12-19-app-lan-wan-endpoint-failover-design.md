# 客户端 LAN/WAN 双地址自动切换设计（类飞牛体验）

> 状态：P0 与 P1（mDNS 局域网发现）均已在本分支（`feat/app-network-address-fallback`）实现；P2 不建中继、仅文档指引。
> 关联：`GET /api/v1/public/server-info`（[openapi.yaml](../../../api/openapi.yaml)）、
> [2026-12-12 V1.3 私有部署设计](2026-12-12-v1.3-private-deployment-album-stability-design.md)。

## 1. 目标体验（对标飞牛客户端）

用户只感知三件事：

1. **在家用内网直连**：同一 Wi-Fi 时走局域网 IP，速度快、不经公网、不用走端口映射；
2. **出门自动走外网**：切到流量/外地 Wi-Fi 后自动改走公网域名（DDNS/反代 HTTPS），记录与照片照常同步；
3. **切换无感、状态可见**：连接页能看到当前走 LAN 还是 WAN、延迟多少；断线换网不需要手动重填地址或重新登录。

实现上借鉴飞牛模式的核心抽象（不复刻其云中继）：

- **一个稳定身份**（飞牛是设备/FN ID，这里是服务端签发的 `server_id`）绑定多个候选地址；
- **多候选并发探测 + 按类型选优**：LAN 优先、失败回退 WAN、上次成功地址（`lastGood`）兜底；
- **身份校验后才信任**：任何候选地址返回的 `server_id` 与档案不一致，立即阻断整次切换；
- **地址自愈**：服务端在 `server-info` 里广播自己的 LAN/WAN，客户端据此刷新档案，路由器 DHCP 换 IP 后仍可达。

## 2. 现状审计（dev 基线，V1.3 `e98966c`）

已有能力（本分支不推翻）：

| 能力 | 位置 |
| :--- | :--- |
| 档案模型 `ServerProfile{lan,wan,manual,lastGood}`，候选按 LAN > lastGood > WAN > manual 去重排序 | `app/lib/core/config/server_profile.dart` |
| 并发探测 `server-info`、 `server_id` 不一致阻断、最低版本门禁 | `app/lib/core/network/server_endpoint_resolver.dart` |
| 连接二维码 `dearbaby://server?v=1&id=&name=&lan=&wan=`（无密钥） | `server_profile.dart` + 服务端管理后台生成、`ServerQrScanPage` 扫码 |
| 服务端 `LAN_BASE_URL`/`WAN_BASE_URL`（env/DB 双源）+ `server-info.endpoints[].priority` 广告 | `server/internal/api/setup_handlers.go`、`server/internal/config/runtime.go` |
| 每服务器 Token/会话隔离、选线后动态 `baseUrl` 注入普通请求、TUS 相对 URL 按当前线路解析 | `app/lib/core/data/app_store.dart`、`api_client.dart` |
| 连接页/网络页 UI、启动与回前台（`onAppResumed`）重探、手动「重新检测」 | `features/server/server_connect_page.dart`、`server_network_page.dart` |
| 安全：公网必须 HTTPS、内网 HTTP 需显式确认、RFC1918/`.local` 私网判定 | `ServerUrlPolicy`、`AppStore._validateServerTransport` |

## 3. 与目标体验的差距

- **G1 前台换网不切换**：Wi-Fi ↔ 蜂窝在 App 前台切换、离开家路由器重启时，只有回前台/手动刷新才重探；进行中的 GET 请求直接失败为 `NETWORK_ERROR`，用户看到离线提示。飞牛是常驻监听网络变化并即时换线。
- **G2 同步与选线竞态**：启动和回前台同时发 `refreshActiveServer`（未 await）和 `refreshFromServer`，后者可能打在已失效的旧地址上白失败一次。
- **G3 地址不自愈**：`_withAdvertisedEndpoints` 只填空不替换。家用路由器 DHCP 换了内网 IP 后，档案里的旧 LAN 永远探测超时（每次冷启白等一个超时），即使经 WAN 连上后服务端已广播新 LAN 也不会更新。
- **G4 探测超时一刀切**：统一 1200ms（探测 Dio 1400ms）。弱蜂窝下 WAN 的 TCP+TLS 握手经常 >1.4s 被误判不可达；而家外探测 LAN 黑洞地址也要等满超时才决定回退。
- **G5 无局域网发现**：用户必须扫码或手输 IP。`lan_discovery` 能力位已预留（V1.3 固定 `false`，OpenAPI 注明 V1.3.1 预留 mDNS），连接页文案明示「在同一 Wi-Fi 下查找」尚未开放。
- **G6 无公网兜底通道**：WAN 依赖用户自备公网域名/DDNS/端口映射或 Tailscale。飞牛有云中继；本项目为自托管隐私定位**不建中继**（见 §6 P2），但要在文档中给出可行的 WAN 部署路径。

## 4. 目标架构

### 4.1 候选来源（优先级即探测/选优顺序）

```text
mDNS 发现（P1，按 server_id 命中后才采信）
  > 档案 LAN（服务端广告地址自愈维护）
  > lastGood（上次成功地址，换网瞬间先试它）
  > 档案 WAN（公网域名，HTTPS 强制）
  > manual（用户手输，兜底）
```

选优规则不变：全部候选并发探测 → 任一可达者 `server_id` 与档案不符则整次阻断（防串台）→ 可达者按类型优先级（LAN > lastGood > WAN > manual）、同级按延迟选第一。LAN 可达时恒选 LAN（在家直连的正确性优先于 WAN 的偶然低延迟）。

### 4.2 触发时机（P0 补齐前两项）

1. 冷启动、App 回前台：先选线完成再同步（G2）；
2. **网络变化监听**：系统网络接口变化（Wi-Fi/蜂窝/断网）时防抖重探（G1）；
3. **请求失败换线重试**：GET 请求连接级失败（无 HTTP 响应）时触发单飞重探，端点变化后原样重试一次（G1）；
4. 手动「重新检测」、切换服务器档案。

### 4.3 防抖与防震荡

- 所有重探入口汇聚为单飞操作（同一时刻只跑一轮探测），防启动/`onAppResumed`/网络监听/失败重试互相踩踏；
- 网络变化事件防抖 800ms（Wi-Fi 关联常抖动多次）；
- 写操作不自动重试：护理记录靠客户端 UUID 幂等 + 离线队列兜底，登录/创建类写请求失败后由上层提示；自动重试仅限无副作用的 GET；
- TUS 上传与预签名 URL 为绝对地址不参与换线重试，分片上传靠续传恢复；TUS 相对 URL 本就按当前活动线路解析，换线后继续同一上传会话（服务端侧同一 `server_id`，会话不绑定 Host）。

## 5. 本分支实现（P0）

| 改动 | 文件 |
| :--- | :--- |
| 分类型超时：LAN 800ms 快失败、WAN/manual 2500ms 容忍弱网 TLS `ServerInfoProbe(url, timeout)` | `server_endpoint_resolver.dart`、`api_repository.dart` |
| 广告地址自愈：经身份校验的 `server-info` 广告 LAN/WAN **替换**档案旧值（广告中没有的类型保留）；公网明文 HTTP 广告被过滤 | `applyAdvertisedEndpoints`（`server_endpoint_resolver.dart`）、`app_store.dart` |
| GET 连接失败 → 单飞重探 → 端点变化则重试一次；端点未变/重探失败不重试 | `api_client.dart`（`onEndpointFailover` 回调）、`app_store.dart` |
| `refreshActiveServer` 单飞；冷启/回前台改为「先选线、后同步」串行 | `app_store.dart` |
| `connectivity_plus` 监听：网络变非 `none` 时防抖重探并同步；注入流便于测试 | `app_store.dart`、`pubspec.yaml` |

无契约变更：`server-info` schema、`endpoints[].type/priority` 语义不变；客户端版本仍以 `min_app_version` 门禁。

## 6. 后续阶段

### P1 局域网发现（mDNS）

- 服务端：Go 侧以 `zeroconf`（`grandcat/zeroconf`）发布 `_dearbaby._tcp`，TXT 携带 `server_id`、端口与版本；`server-info.capabilities.lan_discovery` 置 `true`。发布失败只降级不影响主服务。
- 客户端：`bonsoir`/`nsd` 插件做浏览发现；iOS 需 `NSBonjourServices = _dearbaby._tcp` + `NSLocalNetworkUsageDescription`，Android 需 `CHANGE_WIFI_MULTICAST_STATE` 与组播锁。
- **安全不变**：发现结果只是新增候选，仍必须 `GET server-info` 且 `server_id` 命中已保存档案（扫码首次绑定时）才采信；广播可伪造，故绝不凭广播直接换绑身份。
- 场景：档案 LAN 失效且 WAN 不通（无公网部署的家庭）时，连接页「同一 Wi-Fi 下查找」在后台静默发现并一击连接；冷启选线可把发现结果注入候选首位。

### P2 公网兜底部署（不自建中继）

按隐私与运维成本排序，文档与向导只推荐这些路径：

1. **Tailscale/自建 VPN（推荐）**：服务端与手机同虚拟网，WAN 地址为 MagicDNS 名，全程 WireGuard 加密，无需暴露公网端口；`WAN_BASE_URL=https://<machine>.<tailnet>.ts.net`（应用层再套 TLS 或 tailnet 内 HTTP）。
2. **DDNS + 端口映射 + 反代 TLS**：家路由把 443 映射到反代（Caddy/Nginx），`WAN_BASE_URL=https://baby.example.com`。须提醒证书与强密码，公网明文 HTTP 被客户端强制拒绝。
3. **仅 LAN 部署**：不配 WAN 时出门靠离线队列与回前台同步，功能完整但照片/记录延迟到家。

任何中继方案都会把家庭照片流量引入第三方，与本项目自托管定位冲突，明确不做。

## 7. 服务端配置对应关系

| 配置 | 位置 | 客户端效果 |
| :--- | :--- | :--- |
| `LAN_BASE_URL=http://192.168.1.50:8080` | `.env`/管理后台「系统设置」 | 档案 LAN 候选；`server-info` 广告为 `lan`（优先级 10） |
| `WAN_BASE_URL=https://baby.example.com` | 同上（也可用 `PUBLIC_BASE_URL` 别名） | 档案 WAN 候选；广告为 `wan`（优先级 20） |
| 均未配置 | —— | 回退请求 Host 动态生成单个候选（内网 Host→`lan`，否则→`wan`） |

注意：LAN 地址应尽量填**固定 IP/DHCP 地址保留**；即便变化，P0 自愈后客户端下次经任一可达线路连上即更新。管理后台生成的连接二维码始终是最可靠的首次绑定方式（同时携带 `server_id` 与两地址）。

## 8. 验证

- 单测：分类型超时断言、广告地址替换/过滤、GET 失败换线重试（端点变化重试、未变不重试、POST 不重试）；
- 全量：`flutter analyze && flutter test`；
- 真机手测清单：家中 LAN 连通 → 关 Wi-Fi 切蜂窝应自动走 WAN 且状态页显示 WAN 延迟；蜂窝下回 Wi-Fi 应自动切回 LAN；路由器改 DHCP 地址后经 WAN 同步一次应自愈 LAN；弱网下 WAN 探测不误杀。
