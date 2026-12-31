# 02 · License 文件格式与字段设计

> 目标：定义一份可验签、可唯一标识、可扩展、可选择性保密的 License 文档。
> 现行实现为 **v2 单行格式**；本文同时给出 **v3 目标格式**与迁移策略。

---

## 1. 格式总览

### 1.1 现行 v2（兼容保留）

单行文本，三段：

```text
2|<canonical>|<signatureHex>\n
```

- `2`：格式版本；
- `canonical`：`k=v&k=v&...`，字段顺序固定，值做 URL 转义；
- `signatureHex`：SM2 签名 DER 的 hex。

示例（字段已截断）：

```text
2|license_key=LIC-20261201-7F3A9C1E2B4D6F80&license_type=enterprise&customer=ACME&machine_code=...&issued_at=2026-12-01T00%3A00%3A00Z&...|3045022100...
```

**优点**：单行、易复制、易粘贴、无 JSON 键序问题。
**缺点**：不可读、无 `kid`、扩展字段会破坏旧客户端验签、无法承载密封子对象。

### 1.2 目标 v3（逻辑结构 + 密封载体）

v3 的**逻辑 payload** 如下。正式下发默认使用
[11-License二进制封装与可读字符串.md](11-License二进制封装与可读字符串.md) 定义的
**密封二进制载体（`PLIC1.xxx`）**：CBOR → SM4-GCM → SM2 信封 → SM2 签名 → Base64url。
下面的 JSON 仅用于说明字段语义、审计导出与调试，**不是正式线上格式**。

```json
{
  "schema": "plats-license/v3",
  "alg": "SM2-SM3",
  "kid": "lic-2026-01",
  "payload": {
    "license_id": "0193a7f2-6c1e-7c3a-9f10-2b8d4e6a1c00",
    "license_key": "LIC-20261201-7F3A9C1E2B4D6F80A1B2C3D4",
    "nonce": "9f2c...（128 bit hex）",
    "product": "plats",
    "edition": "enterprise",
    "customer_id": "C-00123",
    "customer_name": "ACME",
    "machine_code": "A1B2...（64 hex）",
    "machine_fp_version": 2,
    "install_id": "ins-7f3a9c1e（安装公钥指纹，密封格式必填）",
    "issued_at": "2026-12-01T00:00:00Z",
    "not_before": "2026-12-01T00:00:00Z",
    "expires_at": "2027-12-01T00:00:00Z",
    "grace_days": 7,
    "max_users": 200,
    "max_services": 4,
    "service_quotas": { "ssl_proxy": 10, "tcps_proxy": 5, "live": 2, "media": 1 },
    "modules": ["ssl_proxy", "tcps_proxy", "live", "media"],
    "features": { "ha": false, "audit_export": true },
    "limits": { "max_nodes": 3, "max_concurrent": 500 },
    "issuer": "plats-license-center",
    "commercial": null
  },
  "sealed": null,
  "signature": "（仅逻辑视图；密封格式的签名在二进制信封内，为 raw r||s 64B）"
}
```

- `payload` 是授权语义的完整集合；
- `sealed` 为可选的密封商业字段（不参与授权判定，单独加密）；
- 正式线上格式的签名不再是"对 JSON 字符串签名"，而是文档 11 的
  "对二进制信封签名 + SM4-GCM 认证"；
- `kid` 决定用哪把公钥验签，支持密钥轮换。

### 1.3 版本兼容策略

| 版本 | 产品行为 |
|---|---|
| v1（HMAC） | 仅迁移期支持，配置开关关闭后拒绝 |
| v2（单行） | 继续支持，直到所有存量授权续期完成 |
| v3（密封二进制 `PLIC1`） | 新签发默认；产品同时支持 v2/v3；逻辑字段见本文，载体见文档 11 |
| 未知版本 | 50018，不猜测、不降级 |

**关键**：不要通过"字段像不像"猜版本；只认显式 `schema` / 首段版本号。

---

## 2. 字段设计

### 2.1 身份与唯一性字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `license_id` | UUIDv7 / ULID | 是 | 授权实例全局唯一 ID；即使续签也保持不变 |
| `license_key` | string(≤128) | 是 | 对人可读的授权编号，`LIC-YYYYMMDD-<32~48 hex>`；≥96 bit 随机 |
| `nonce` | hex(32) | 是 | 每次签发唯一，防重放/防碰撞；续签也生成新 nonce |
| `activation_code` | 不在文件中 | — | 单独下发，只存哈希 |
| `install_id` | string(≤64) | v3 是 | 安装标识 = `SM3("plats-install-v1", install_pub, machine_code)` 短码；与 `rid` 共同绑定 |
| `issuer` | string(≤100) | 是 | 签发方标识，区分测试/正式 |
| `kid` | string(≤64) | v3 是 | 签名密钥 ID |
| `schema` | string | v3 是 | 固定 `plats-license/v3` |

**唯一性保证**：

1. 签发库 `UNIQUE(license_id)`、`UNIQUE(license_key)`、`UNIQUE(nonce)`；
2. 产品库 `UNIQUE(license_key)`，同一时刻仅一条 `is_active=1`；
3. 文件内容哈希（SHA-256）入库，重复导入直接拒绝；
4. 激活码 `UNIQUE(hash)`，默认一次性。

### 2.2 产品与客户字段

| 字段 | 类型 | 说明 |
|---|---|---|
| `product` | string | 产品标识，防止 A 产品授权用于 B 产品 |
| `edition` / `license_type` | enum | `trial/standard/enterprise`，白名单校验 |
| `customer_id` | string | 客户编号，用于对账 |
| `customer_name` | string | 展示名，长度 ≤200，禁止控制字符 |
| `deployment_id` | string | 可选，多环境（生产/灾备）区分 |

### 2.3 绑定字段

| 字段 | 类型 | 说明 |
|---|---|---|
| `machine_code` | hex(64) | 复合硬件指纹；空表示不绑定（不推荐） |
| `machine_fp_version` | int | 指纹算法版本，换算法时递增 |
| `install_id` | string | v3 必选：`SM3("plats-install-v1", install_pub, machine_code)` 短码；与 `machine_code` 共同绑定 |
| `bind_mode` | enum | `machine` / `install` / `none` |

**机器指纹建议组成**（任取稳定项，版本化）：

```text
machine_code = SHA256(
  "plats-fp-v2|" +
  smbios_uuid + "|" +
  board_serial + "|" +
  disk_serial + "|" +
  cpu_id + "|" +
  sorted(mac_addresses) + "|" +
  os_install_id
)[:64]
```

- 不要只用 MAC：容器/多网卡/虚拟网卡会漂移，且易伪造；
- 允许签发端选择"稳定子集"，并在申请文件中带上各分量哈希，便于人工核对；
- 指纹变化超过阈值时走换绑流程，不自动放宽。

### 2.4 时间字段

| 字段 | 类型 | 说明 |
|---|---|---|
| `issued_at` | RFC3339 UTC | 签发时间 |
| `not_before` | RFC3339 UTC | 生效时间；缺省等于 `issued_at` |
| `expires_at` | RFC3339 UTC | 到期时间，必须晚于 `not_before` |
| `grace_days` | int(0–365) | 宽限天数 |
| `clock_policy` | object | v3 可选：允许的回拨/前跳容差、最大离线天数 |

时间统一使用 **UTC、秒级、RFC3339**（`2006-01-02T15:04:05Z`），
禁止带本地时区或纳秒，避免跨语言序列化差异导致验签失败。

### 2.5 授权范围字段

| 字段 | 类型 | 语义 |
|---|---|---|
| `modules` | string[] | 已授权业务模块 ID；核心模块始终放行 |
| `features` | map[string]bool | 功能开关（非数量型） |
| `max_users` | int | 用户数上限；0 表示不限（需明确配置） |
| `max_services` | int | 服务"种类"上限；0 表示不限 |
| `service_quotas` | map[string]int | 每类服务实例上限；键缺失=未授权，值 0=已禁用 |
| `limits` | map[string]int | 扩展限制：`max_nodes`、`max_concurrent`、`max_storage_gb` 等 |
| `module_expiries` | map[string]time | v3 可选：模块独立到期时间 |

**语义必须严格区分**：

| 情况 | 含义 | 用户提示 |
|---|---|---|
| 键不存在 | 从未授权该服务 | "未购买，请联系销售" |
| 键存在且值为 0 | 已授权但被禁用 | "该服务已关闭，请在授权中心开通" |
| 值 > 0 且 current ≥ 值 | 达上限 | "已达授权上限，请扩容" |

### 2.6 商业与展示字段

| 字段 | 说明 |
|---|---|
| `commercial` | 可选：合同号、单价、折扣、PO 号等；**不参与授权判定** |
| `support_level` | 支持等级，仅展示 |
| `notes` | 备注，仅展示，禁止超长 |

**机密性处理**：

- **默认整份密封**：授权 payload 经确定性 CBOR 后，用 SM4-GCM 加密，
  内容密钥再用"安装公钥"做 SM2 信封封装，最后用厂商私钥签名并输出 `PLIC1.xxx`。
  因此旁观者、其他客户、邮件/工单/日志链路都看不到授权字段与商业条款；
  详见 [11-License二进制封装与可读字符串.md](11-License二进制封装与可读字符串.md)。
- **边界**：被授权客户本人持有安装私钥，可以解出自己的授权内容——这与合同知情一致，
  不是安全缺陷；真正要保护的是厂商私钥、其他客户数据与传输/存储链路。
- `commercial` 可进一步放入 `sealed` 子对象，用同一安装公钥单独加密，
  运行时仅在本地展示，不参与授权判定；
- 无论是否加密，都禁止把价格、成本、内部备注写进 License 或日志。

### 2.7 字段级校验规则

| 字段 | 规则 | 失败码 |
|---|---|---|
| `license_id` | 非空、格式合法、唯一 | 50001 |
| `license_key` | 1–128，字符集 `A-Z0-9-_` | 50001 |
| `schema`/版本 | 必须受支持 | 50018 |
| `kid` | 必须在内置公钥集合中 | 50019 |
| `machine_code` | 空或 hex，长度符合版本 | 50001 |
| `install_id` | v3 必填，等于 `SM3(安装公钥)` 短码 | 50001/50021 |
| header `rid` | 等于本机安装公钥指纹 | 50027 |
| header `kid`/`ekid` | 在已知密钥表 | 50019 |
| header `plen` | >0 且 ≤ 解压上限 | 50028 |
| header `phash` | 等于 `SM3(plaintext)` | 50028 |
| `issued_at` | 非零、≤ 签发端当前时间 + 5min | 50001 |
| `not_before` | 非零或等于 issued_at；≤ expires_at | 50001 |
| `expires_at` | 非零、> not_before；导入时允许已过期但标记 expired | 50002 |
| `grace_days` | 0–365 | 50001 |
| `max_users` | ≥0 | 50001 |
| `service_quotas` | 非空键、值≥0、种类数 ≤ max_services | 50001 |
| `modules` | 非空字符串、无重复、必须在模块注册表 | 50001/50007 |
| `features` | 键在已知特性表内 | 50001 |

---

## 3. Canonical 规范化

### 3.1 为什么必须规范化

签名针对字节，不针对"语义"。同一份 payload 若序列化方式不同（键序、空格、数字格式、时间格式），
签名就会对不上。因此必须定义**唯一**的 canonical 规则。

### 3.2 v2 规则（现行）

- 固定字段顺序：`license_key, license_type, customer, machine_code, issued_at, not_before, expires_at, grace_days, max_services, service_quotas, max_users, authorized_modules, features, issuer`；
- `k=v` 用 `&` 连接；
- 值用 `url.QueryEscape`；
- 对象/数组用 Go `json.Marshal`（键按字母序）；
- 时间用 UTC 秒级 RFC3339。

**风险**：新增字段必须追加到末尾，且旧客户端不认识新字段会导致 canonical 重算不一致。
因此**字段集合一旦发布不可变**，扩展必须升版本。

### 3.3 v3 规则（目标）

**正式载体（密封二进制）**：v3 不再对 JSON 字符串签名，而是对**二进制信封**签名：

```text
sig = SM2_Sign(priv,
        SM3("PLATS-LICENSE-SEALED-V1\0" ||
            magic || version || type || alg || flags ||
            header || wrapped_key || nonce || ciphertext))
```

- 序列化：确定性 CBOR（RFC 8949 §4.2），保证同语义只有一种字节表示；
- 加密：SM4-128-GCM，AAD 绑定语义头与 header；
- 密钥封装：SM2 C1C3C2 封装内容密钥；
- 文本：Base64url（默认）或 Crockford Base32（人工抄写）。

完整定义见 [11-License二进制封装与可读字符串.md](11-License二进制封装与可读字符串.md)。

**逻辑视图（调试/审计/导出）**：若需要人类可读形式，使用 JCS：

1. 对象键按 UTF-16 码元升序；
2. 无空白；
3. 字符串按 JSON 最小转义；
4. 数字用最短表示，禁止 `1.0`、`1e3`；
5. 布尔/`null` 固定小写；
6. 时间统一字符串，不使用数字时间戳。

签名输入（仅用于逻辑导出，不是线上格式）：

```text
"PLATS-LICENSE-V3\0" || JCS(payload)
```

`sealed` 若存在，签名输入追加：

```text
"\0SEALED\0" || JCS(sealed)
```

**域分隔前缀**防止把 License 签名复用到其他协议（如激活响应、时间令牌）。

### 3.4 验签顺序（不可调换）

**v3 密封格式**：

```text
1. 识别前缀（PLIC1. / PLIC1-）；未知 50018；
2. Base64url/Base32 解码，限制长度；失败 50025；
3. 解析固定头：magic/version/type/alg/flags/各长度，严格边界；
4. 校验 CRC32C（只防误码）；
5. 解析 CBOR header；校验类型/算法/压缩标志一致性；
6. 按 header.kid 选厂商公钥；未知 50019；
7. 对整个信封验签；失败 50003；
8. 用安装私钥解 CK；失败 50026；
9. SM4-GCM 解密并校验 tag；失败 50026；
10. 去填充/解压（限长）；失败 50028；
11. 校验明文长度与 SM3 哈希；
12. CBOR 解码 payload；失败 50001；
13. 校验 header.rid 与本机安装公钥指纹；失败 50027；
14. 校验字段语义（时间、配额、模块）；
15. 校验 machine_code / install_id；
16. 校验吊销/时间策略；
17. 才允许落库或生效。
```

**v2 明文格式（兼容）**：

```text
1. 读取显式版本（schema/首段），不支持则 50018；
2. 解析 payload；解析失败 50001；
3. 用 payload **重新计算** canonical（绝不用文件里带的 canonical）；
4. 按 kid 选公钥；
5. 验签；失败 50003；
6. 校验字段语义（时间、配额、模块）；
7. 校验机器码/安装标识；
8. 校验吊销/时间策略；
9. 才允许落库或生效。
```

> 现行实现 `VerifyLicenseDocument` 已按 v2 顺序执行第 2–6 步，值得保留；
> 但单行格式直接使用文件中的 canonical，需确认 canonical 与 payload 重算一致
> （签发端 `verifyProduced` 已做自检）。

---

## 4. 输入输出示例

### 4.1 导入请求（文件）

```http
POST /api/v1/license/import
Content-Type: multipart/form-data; boundary=...

--boundary
Content-Disposition: form-data; name="license_file"; filename="plats.plic"
Content-Type: text/plain; charset=ascii

PLIC1.hQ3s7K2m9Q4x...
--boundary--
```

也支持 `name="license_text"` 直接粘贴 `PLIC1.` 字符串；旧格式 `2|...` / JSON 仅在配置允许时接受。

### 4.2 导入响应

```json
{
  "code": 0,
  "message": "License 导入成功",
  "data": {
    "id": 12,
    "format": "plic1",
    "license_id": "0193a7f2-...",
    "license_key": "LIC-20261201-7F3A9C1E2B4D6F80A1B2C3D4",
    "license_type": "enterprise",
    "expires_at": "2027-12-01T00:00:00Z",
    "authorized_modules": ["ssl_proxy", "tcps_proxy"],
    "max_users": 200,
    "machine_code": "A1B2...（仅管理员可见，普通视图脱敏）",
    "file_sha256": "..."
  }
}
```

### 4.3 导入失败

```json
{
  "code": 50003,
  "message": "授权文件无效或与本机不匹配",
  "data": null
}
```

**错误信息不得包含**：私钥路径、完整机器码、内部堆栈、canonical/明文 payload、
解密失败细节（只写审计）。

---

## 5. 文件命名与分发

| 项 | 规则 |
|---|---|
| 文件名 | 密封授权 `plats-<customer_id>-<license_key后8位>.plic`；旧版 `.lic` 保留兼容 |
| 编码 | 密封格式：ASCII 单行 `PLIC1.xxx`（可 76 列换行）；旧版 UTF-8 无 BOM、LF 结尾 |
| 大小上限 | 密封文本 2 MB；旧版 1 MB |
| 分发 | 签发中心下载 / 邮件附件 / 客户门户 / 复制粘贴；密封字符串可贴工单，旧明文禁止 |
| 校验 | 同时提供 SHA-256 与签名指纹，便于人工核对 |

---

## 6. 版本演进规则

1. **只增不改**：已发布字段的名称、类型、语义不可变；
2. **扩展升版本**：新增授权维度 → v3/v4，不原地加字段；
3. **双读单写**：产品同时读 N 与 N-1；签发端只写最新；
4. **下线窗口**：旧版本至少保留 12 个月或直到存量授权全部续期；
5. **kid 轮换**：新增公钥不删除旧公钥，按 `kid` 选择；
6. **废弃字段**：保留解析但不参与判定，日志告警。

---

## 7. 与现行代码的差异清单

| 项 | 现行 | 目标 |
|---|---|---|
| 文件格式 | v2 单行明文 | v2 兼容 + v3 密封二进制（`PLIC1`） |
| 载体机密性 | 无（明文可读） | 默认密封：SM4-GCM + SM2 信封 |
| 密钥标识 | 无 | `kid`（签名）+ `ekid`（加密） |
| license_id | 无（只有 license_key） | UUIDv7 |
| nonce | 无 | 128 bit |
| 机器指纹 | MAC+OS+ARCH | 复合指纹 + 版本 |
| install_id | 无 | 必选（密封格式的接收方绑定） |
| 模块独立到期 | 无 | `module_expiries` |
| 商业字段 | 明文 | 随整份密封 + 可选 `sealed` 子对象 |
| 激活码一次性 | 否 | 是 |
| 领域分隔 | 无 | 有 |
| 签名算法标识 | 常量 | header 内 `alg` + `kid` |

**迁移建议**：先补 `license_id`/`nonce`/`kid`/安装密钥对到 v2 扩展（仅签发端使用，产品忽略未知字段），
新签发优先输出 v3 密封文件；待存量授权续期后再关闭明文。不要在 v2 中改变 canonical 字段顺序。