# 02 · 时间令牌与可信 NTP

> 本文定义 License 体系的可信时间增强：时间令牌、NTS/NTP、离线降级。
>
> 先说结论：
>
> - **离线签发不依赖时间令牌**，签发的 License 在纯离线环境必须可用；
> - **时间令牌是在线增强**，用于修正本地时钟偏差、检测快照回滚；
> - **可信 NTP 是可选增强**，没有 NTP 时使用本地水位 + 单调时钟；
> - **纯离线 + root** 仍无法 100% 防时间篡改，目标只是“回拨不续命、异常可检测”。

---

## 1. 为什么需要可信时间

License 的有效期判断不能直接用系统墙钟：

- 回拨墙钟 → 过期授权复活；
- 前拨墙钟 → 合法授权误过期；
- 虚拟机快照 → 本地水位一起回滚；
- 容器暂停 → 墙钟/单调时钟可能停走。

本地防线：

```text
授权时间 L = max(墙钟, 历史水位 H, 单调时间 M)
```

可信时间 `S` 的作用：

1. 修正本地时钟偏差；
2. 给水位一个外部锚点；
3. 检测“本地水位被回滚/污染”。

---

## 2. 时间来源分级

| 级别 | 来源 | 可信度 | 离线可用 | 用途 |
|---|---|---|---|---|
| T0 | 厂商签名时间令牌 | 最高 | 否（需获取） | 在线校准、快照检测 |
| T1 | NTS / 多源 NTP 共识 | 高 | 需网络/本地源 | 在线/内网校准 |
| T2 | 本地 GPS/原子钟/受控 NTP | 高 | 是 | 高安全离线环境 |
| T3 | 单调时钟 + 历史水位 | 中 | 是 | 默认兜底 |
| T4 | 系统墙钟 | 低 | 是 | 仅无其它来源时 |

**原则**：高级别来源不可用时，逐级降级；不得因为“拿不到令牌”而阻断已签发 License 的运行。

---

## 3. 时间令牌

### 3.1 定位

- 由厂商 License 服务端签发（可选功能）；
- 只有**联网客户**能获取；
- 离线签发场景不生成、不依赖时间令牌；
- 令牌不能替代 License 本身的有效期字段，只用于校准“现在几点”。

### 3.2 格式

```json
{
  "schema": "plats-time-token/v1",
  "kid": "time-2026-01",
  "license_key": "LIC-20261201-...",
  "machine_fp": "A1B2C3D4",
  "install_id": "ins-7f3a9c1e",
  "nonce": "c3d4...（客户端随机数）",
  "server_time": "2026-12-01T12:00:00Z",
  "issued_at": "2026-12-01T12:00:00Z",
  "expires_at": "2026-12-01T13:00:00Z",
  "sequence": 1024,
  "signature": "base64url(raw64)"
}
```

字段说明：

| 字段 | 说明 |
|---|---|
| `kid` | 时间令牌公钥 ID，与 License 签名密钥分离 |
| `license_key` | 绑定授权，防止令牌跨客户使用 |
| `machine_fp` | 机器指纹短码 |
| `install_id` | 安装标识，绑定安装密钥 |
| `nonce` | 客户端一次性随机数，防重放 |
| `server_time` | 服务端当前时间（UTC） |
| `issued_at` / `expires_at` | 令牌有效期，默认 1 小时 |
| `sequence` | 单调递增序号，防旧令牌重放 |
| `signature` | SM2-SM3，域前缀 `PLATS-TIME-TOKEN-V1\0` |

### 3.3 签发接口（可选）

```http
POST /api/v1/license/time
Authorization: License <activation_code 或 machine_token>
Content-Type: application/json
```

请求：

```json
{
  "license_key": "LIC-...",
  "machine_code": "A1B2...",
  "install_id": "ins-7f3a9c1e",
  "nonce": "客户端随机数"
}
```

响应：见 3.2。

服务端校验：

1. License 存在、未吊销、未过期；
2. `machine_code` / `install_id` 与存根一致；
3. 请求频率限制（每机器每小时 N 次）；
4. 记录 `last_token_sequence`、`last_seen_server_time`。

### 3.4 客户端校验

```text
1. 按 kid 选时间令牌公钥；未知 → 拒绝
2. 验签（域前缀固定）
3. license_key / machine_fp / install_id 与本机一致
4. nonce 与本次请求一致
5. sequence > 上次 sequence
6. 用令牌自身 server_time 判断在 [issued_at, expires_at]
7. 检查 server_time 与本地水位：
   - S >= H - back_tolerance → 接受 S
   - S < H - back_tolerance  → 保留 H，记 watermark_conflict
8. 通过后 S 作为可信时间，更新水位（受策略约束）
```

**不能只信 `server_time` 而不看本地**：否则重放旧令牌可把时间拉回过去。
必须同时校验 nonce、sequence、TTL、绑定字段。

### 3.5 缓存

| 项 | 默认 |
|---|---|
| 令牌 TTL | 1 小时 |
| 离线缓存上限 | 24 小时 |
| 最大时钟偏差 | 5 分钟 |
| 刷新提前量 | 10 分钟 |

离线超过 `token_cache_max` 后：

- 不阻断已签发 License（否则离线客户停服）；
- 标记 `stale_offline`；
- 继续使用水位 + 单调时钟；
- 前端提示“长时间未校准”。

### 3.6 重放与时钟回拨

| 攻击 | 防护 |
|---|---|
| 抓包重放旧令牌 | nonce + sequence + TTL + 绑定 |
| 改 server_time | 签名失败 |
| 用别人的令牌 | license_key/machine/install 绑定 |
| 用旧令牌把时间拉回 | S < H - 容差时保留 H，记冲突 |
| 伪造令牌 | 无私钥无法签名 |

### 3.7 服务端水位（可选）

服务端为每个 `license_key + install_id` 维护：

```text
last_seen_server_time
last_seen_client_time
last_seen_at
last_token_sequence
```

每次签发令牌：

- 若 `client_time < last_seen_server_time - 容差` → 疑似回拨/快照回滚，拒绝并告警；
- 否则更新 `last_seen_server_time`；
- 这样即使本地水位被快照回滚，联网后服务端能发现。

> 该能力只对联网客户有效。离线客户没有服务端水位，属于残余风险。

---

## 4. 可信 NTP / NTS

### 4.1 为什么不是“直接用 NTP”

- 本地 root 可以劫持 NTP；
- 单源 NTP 可被投毒；
- 无网络环境没有 NTP。

因此 NTP 只作为“提高门槛”的来源，不作为唯一信任根。

### 4.2 优先级

```text
1. 签名时间令牌（T0）
2. NTS（RFC 8915）
3. 多源 NTP 共识（≥3 源，中位数）
4. 本地 GPS/原子钟/受控 NTP（T2）
5. 单调时钟 + 水位（T3）
6. 系统墙钟（T4）
```

### 4.3 多源共识

```text
samples = 查询 N 个服务器（N >= 3）
过滤：超时、根距离过大、明显离群
取中位数 median
若 max - min > 5 分钟 → 标记 ntp_inconsistent，不采用
若 |median - H| > back_tolerance 且 median < H → 拒绝（疑似投毒/回拨）
若 median > H + forward_tolerance → 仅记录，不直接推进水位
```

### 4.4 NTS

- 优先使用 NTS，校验服务器证书与 cookies；
- 无 NTS 时，至少多源 + 证书固定的 HTTPS Date 交叉校验；
- HTTPS Date 仅作辅助，可被本地代理/MITM 伪造。

### 4.5 离线环境

- 允许配置本地 NTP 源：GPS/北斗授时、原子钟、机房统一时钟；
- 本地源仍可能被 root 改，但比公网 NTP 可控；
- 无任何时间源时，不阻断 License，使用 T3。

### 4.6 轮询

| 场景 | 频率 |
|---|---|
| 在线 | 每 1–6 小时 |
| 快照/回拨告警后 | 立即重试，退避 |
| 离线 | 不轮询 |
| 启动 | 尝试一次，失败不阻断 |

---

## 5. 与 LicenseClock 的整合

### 5.1 数据流

```text
墙钟 W ─┐
单调 M ─┼─► LicenseClock ─► L（授权时间）
水位 H ─┤
令牌 S ─┘
NTP  S' ─┘
```

### 5.2 决策顺序

```text
1. 若有效令牌 S 存在：
     if S < H - back_tolerance:
         L = H; anomaly = watermark_conflict
     else:
         L = S; 更新 H
2. 否则若 NTP 共识 S' 可用：
     同令牌逻辑（但不推进 H 到明显未来）
3. 否则同启动：
     L = max(monoNow, H)
     回拨/前跳记异常
4. 否则跨启动：
     L = max(wall, H)
     wall < H - 容差 → rollback
```

### 5.3 不变量

| 编号 | 不变量 |
|---|---|
| I1 | `L` 不因墙钟回拨而减小 |
| I2 | `L >= H` |
| I3 | `H` 单调不减 |
| I4 | 同启动内 `L` 不超过 `monoNow + 容差` |
| I5 | 令牌 `S` 只有在通过绑定/重放/TTL 后才可采用 |
| I6 | 任何异常不得静默清除，必须写审计 |

### 5.4 异常与业务策略

| 异常 | 业务 | UI |
|---|---|---|
| `rollback` | 继续按 H 判定 | 黄色横幅 |
| `forward` | 按单调时间封顶 | 黄色横幅 |
| `watermark_conflict` | 保留 H，不倒退 | 黄色横幅 + 建议校准 |
| `token_replay` | 拒绝该令牌 | 记安全事件 |
| `stale_offline` | 继续运行 | 提示长时间未校准 |
| `ntp_inconsistent` | 不采用该结果 | 仅日志 |

> 默认“告警不阻断”：已签发 License 不应因为时间源不可用而停服。
> 只有“授权已过期”才阻断。

---

## 6. 离线场景的明确结论

| 问题 | 结论 |
|---|---|
| 离线签发需要时间令牌吗？ | **不需要** |
| 离线使用需要 NTP 吗？ | **不需要** |
| 离线能否检测回拨？ | 能，靠水位 + 单调时钟；跨重启回拨靠水位 |
| 离线能否检测快照回滚？ | 本地不能完全检测；联网/服务端水位可检测 |
| 离线能否实时吊销？ | 不能；吊销需 CRL 送达，见文档 03 |
| 时间令牌离线可用吗？ | 只能缓存短时间；过期后降级到水位 |

---

## 7. 配置

```yaml
license:
  clock:
    back_tolerance: 5m
    forward_tolerance: 10m
    persist_interval: 60s
    max_offline_days: 30
    require_trusted_time: false   # 离线默认 false
    token_cache_max: 24h
  time_token:
    enabled: false                # 离线签发默认关闭
    kid: time-2026-01
    ttl: 1h
    endpoint: ""                  # 可选：/api/v1/license/time
  ntp:
    enabled: false                # 离线默认关闭
    servers: []
    min_sources: 3
    max_skew: 5m
    poll_interval: 6h
  nts:
    enabled: false                # 离线默认关闭
    servers: []                   # NTS-KE host 或 host:4460
    min_sources: 1
    max_skew: 5m
```

**默认值**：离线部署全部关闭，不访问网络；需要在线增强时显式打开。
优先级：时间令牌 → NTS → SNTP → 水位/单调时钟。

---

## 8. 测试矩阵

| 编号 | 场景 | 期望 |
|---|---|---|
| T-01 | 无令牌、无 NTP、离线 | 用水位/单调，正常运行 |
| T-02 | 过期后回拨 | expired，rollback |
| T-03 | 同启动前跳 10 年 | 不误杀，forward |
| T-04 | 跨重启回拨 | expired，rollback |
| T-05 | 有效令牌 | 采用 S，更新 H |
| T-06 | 重放旧令牌 | 拒绝 |
| T-07 | 令牌机器/安装不匹配 | 拒绝 |
| T-08 | 令牌签名伪造 | 拒绝 |
| T-09 | S < H - 容差 | 保留 H，watermark_conflict |
| T-10 | NTP 多源不一致 | 不采用 |
| T-11 | NTP 单源投毒 | 中位数/多源抵抗 |
| T-12 | 令牌过期后离线 | 降级 T3，不阻断 |
| T-13 | 快照回滚后联网 | 服务端水位发现 |
| T-14 | 时区变化 | 全 UTC，无影响 |
| T-15 | 并发 Now() | 无竞态 |

---

## 9. 代码落点（已实现）

| 文件 | 内容 |
|---|---|
| `backend-go/internal/modules/license_server/timetoken.go` | 服务端签发时间令牌 |
| `backend-go/internal/modules/license_server/handler.go` | `POST /api/v1/license/time` |
| `backend-go/internal/modules/license/timetoken.go` | 产品端拉取/验签/绑定校验 |
| `backend-go/internal/modules/license/ntp.go` | 多源 SNTP 校准、中位数/偏差校验 |
| `backend-go/internal/modules/license/nts.go` | NTS（RFC 8915）多源校准，基于 beevik/nts；会话/cookie 缓存 24h |
| `backend-go/internal/modules/license/clock.go` | `ApplyTrusted` 校准水位 |
| `backend-go/internal/modules/license/handler.go` | `POST /api/v1/license/clock/sync` |

当前实现：

- 时间令牌与 License 使用同一签发私钥/`kid`，但域分隔为 `PLATS-TIME-TOKEN-V1\0`；
- 令牌 TTL 1 小时；
- 产品端校验 `license_key / machine_fp / install_id / nonce / 时间窗口 / 签名`；
- 可信时间低于水位时保留水位并记录 `watermark_conflict`；
- 离线未配置 `LICENSE_TIME_URL` 时返回 50016，不阻断授权。

NTP 已实现多源 SNTP；NTS（RFC 8915）已通过 `github.com/beevik/nts` 接入，支持多源中位数校准。
