# 11 · License 二进制封装与可读字符串（密封格式）

> 解决的问题：
> - 现在的申请文件是 `k=v&k=v` 明文，主机名、机器指纹、平台信息全部裸露；
> - 现在的 `.lic` 是 `2|license_key=...&expires_at=...|sig` 明文，授权范围、客户、配额、到期时间全部可读；
> - 只做 Base64/二进制化**不是加密**，必须同时做“二进制序列化 + 认证加密 + 数字签名 + 文本封装”。
>
> 本文定义 **v3-sealed**：把系统信息/授权内容编码为确定性二进制，使用 SM4-GCM 加密、
> SM2 信封封装密钥、SM2-SM3 签名，最后输出 `PLIC1.xxx` / `PLRQ1.xxx` 可读字符串。
>
> 适用：
> - 申请文件（机器 → 厂商）：`PLRQ1`
> - 授权文件（厂商 → 机器）：`PLIC1`
> - 兼容：现有 v1 HMAC、v2 明文单行继续可读，按配置逐步下线。

---

## 0. 一句话方案

```text
申请文件：
  系统信息 → 确定性 CBOR → 压缩/填充 → SM4-GCM 加密
  → SM2 加密内容密钥（厂商加密公钥）→ SM2 签名（本机安装私钥）
  → 二进制信封 → Base64url → PLRQ1.xxxx

授权文件：
  授权 payload → 确定性 CBOR → 压缩/填充 → SM4-GCM 加密
  → SM2 加密内容密钥（本机安装公钥）→ SM2 签名（厂商签发私钥）
  → 二进制信封 → Base64url → PLIC1.xxxx
```

**安全性质**：

| 性质 | 由什么保证 |
|---|---|
| 机密性 | SM4-GCM + SM2 信封；只有目标接收方能解出内容密钥 |
| 完整性 | SM2 签名覆盖固定头（含全部长度）/header/封装密钥/密文 + GCM 认证标签 + CRC32C |
| 真实性 | 授权由厂商私钥签名；申请由本机安装私钥签名 |
| 唯一性 | `license_id` + `nonce` + 接收方指纹绑定 |
| 抗重放 | 接收方绑定 + nonce + 有效期 + 服务端水位 |
| 可读字符串 | Base64url（默认）/ Crockford Base32（人工抄写） |

> **重要**：二进制化/编码只提高阅读门槛，真正提供机密性的是加密。
> 只做 CBOR/Base64 而不加密，等于把明文换成另一种明文。

---

## 1. 为什么不能只做“二进制化”

| 方案 | 防篡改 | 防查看 | 结论 |
|---|---|---|---|
| 明文 JSON | ❌（靠签名） | ❌ | 现状 |
| CBOR 二进制 | ❌ | ❌（工具可解） | 仅紧凑 |
| Base64 | ❌ | ❌（一行命令解） | 仅传输 |
| CBOR + Base64 | ❌ | ❌ | 伪安全 |
| CBOR + 加密 + 签名 + Base64 | ✅ | ✅ | **本方案** |
| 加密 + 不签名 | ✅ | ✅ | 可被替换/伪造 |
| 签名 + 不加密 | ✅ | ❌ | 现状的完整性版本 |

**结论**：必须“先序列化、再加密、再签名、最后编码”，缺一不可。

---

## 2. 总体流水线

### 2.1 申请文件（机器 → 厂商）

```text
1. 首次运行生成安装密钥对 (SM2)
   install_priv → OS 安全存储/TPM
   install_pub  → 可公开，写入申请文件头

2. 采集系统信息（最小化）
   （可选）读取并校验 install_state.bin，命中则复用哈希
   install_id / machine_code / fp_version / hostname / os /
   arch / kernel / components(哈希) / agent_version / nonce

3. 确定性 CBOR 编码 → 可选压缩 → 填充
4. 随机内容密钥 CK + 12B nonce
5. SM4-GCM(CK, nonce, plaintext, AAD=语义头+header)
6. SM2-Encrypt(厂商加密公钥, CK) → wrapped_key
7. 构造固定头（长度已知，sig_len=64）
8. SM2-Sign(install_priv, domain||fixed||header||wrapped||nonce||ct)
9. 组装二进制信封 + CRC32C
10. Base64url → "PLRQ1.xxxx"
```

### 2.2 授权文件（厂商 → 机器）

```text
1. 从申请文件取 install_pub / install_id / machine_code
2. 组装授权 payload（license_id/key/到期/模块/配额/功能）
3. 确定性 CBOR → 可选压缩 → 填充
4. 随机 CK + 12B nonce
5. SM4-GCM(CK, nonce, plaintext, AAD=语义头+header)
6. SM2-Encrypt(install_pub, CK) → wrapped_key
7. 构造固定头（长度已知，sig_len=64）
8. SM2-Sign(厂商签发私钥, domain||fixed||header||wrapped||nonce||ct)
9. 组装二进制信封 + CRC32C
10. Base64url → "PLIC1.xxxx"
```

### 2.3 产品侧打开授权

```text
1. 识别前缀 PLIC1. / PLIC1-；否则走 v2 兼容
2. Base64url/Base32 解码 → 二进制（限长）
3. 校验 magic/version/type/alg/flags/sig_len=64
4. 严格按长度字段切分 header/wrapped/nonce/ct/sig，禁止尾随字节
5. 校验 CRC32C（只防误码，不防篡改）
6. 解析 header（CBOR），检查 kid/ekid/recipient/压缩标志一致性
7. 用厂商公钥验签整个信封（在解密之前！）
8. 用安装私钥 SM2 解密 wrapped_key → CK
9. SM4-GCM 解密 + 校验 tag（AAD=语义头+header）
10. 去填充 → 解压（限长）→ 校验 plen/phash → CBOR 解码 → 字段校验
11. 机器/安装绑定、到期/时钟、吊销、配额
12. 成功后才落库/生效
```

**顺序不可调换**：先验签，再解密。避免对未认证密文做解密，降低填充/错误预言机风险。

---

## 3. 二进制信封格式

### 3.1 固定头（24 字节，大端）

| 偏移 | 长度 | 字段 | 说明 |
|---|---|---|---|
| 0 | 4 | `magic` | `PLIC`（授权）/ `PLRQ`（申请） |
| 4 | 1 | `version` | 固定 `1` |
| 5 | 1 | `type` | `1`=license，`2`=request |
| 6 | 1 | `alg` | `1`=SM2-SM3 + SM4-128-GCM |
| 7 | 1 | `flags` | bit0 压缩；bit1 填充；其余 0（编码方式不属于二进制） |
| 8 | 2 | `header_len` | CBOR header 长度，≤8192 |
| 10 | 2 | `wrapped_len` | SM2 加密后的 CK，≤512 |
| 12 | 1 | `nonce_len` | 固定 `12` |
| 13 | 2 | `sig_len` | v1 固定 `64`（SM2 原始 `r\|\|s`） |
| 15 | 4 | `ct_len` | 密文长度，≤1 MiB |
| 19 | 5 | `reserved` | 全 0，未来扩展 |

> **固定签名长度**：v1 使用 64 字节原始签名（r 32B + s 32B），不使用可变长 DER。
> 这样所有长度字段在签名前已知，固定头可以整体纳入签名，消除"长度字段循环依赖"。

### 3.2 变长区

```text
offset 24                    header (CBOR)
24 + header_len              wrapped_key (SM2 C1C3C2)
...                          nonce (12B)
...                          ciphertext (SM4-GCM)
...                          signature (SM2 raw r||s, 64B)
末尾 4B                      crc32c(前面所有字节)
```

### 3.3 Header（CBOR map）

授权：

```json
{
  "t": "license",
  "v": 1,
  "alg": "SM2-SM3+SM4-GCM",
  "kid": "lic-2026-01",
  "ekid": "install-A1B2C3D4",
  "rid": "A1B2C3D4E5F6...",
  "lid": "0193a7f2-6c1e-7c3a-9f10-2b8d4e6a1c00",
  "n": "9f2c...（128 bit hex）",
  "iat": "2026-12-01T00:00:00Z",
  "exp": "2027-12-01T00:00:00Z",
  "comp": "zstd",
  "plen": 812,
  "phash": "SM3(plaintext) hex"
}
```

> `plen` 是**压缩前的原始明文长度**（用于解压上限与完整性核对），
> 不是填充后的长度；填充后长度由固定头 `ct_len` 与解填充规则确定。
> 压缩/填充开关在固定头 `flags` 中，已纳入 AAD 与签名。

申请：

```json
{
  "t": "request",
  "v": 1,
  "alg": "SM2-SM3+SM4-GCM",
  "kid": "install-A1B2C3D4",
  "ekid": "enc-2026-01",
  "rid": "9F2C3D4E（厂商加密公钥指纹）",
  "n": "c3d4...（128 bit hex）",
  "iat": "2026-12-01T00:00:00Z",
  "comp": "zstd",
  "plen": 356,
  "phash": "SM3(plaintext) hex",
  "req_pub": "安装公钥（原始点/SPKI）"
}
```

- 申请的接收方是**厂商加密公钥**，因此 `ekid`/`rid` 指向厂商加密密钥；
- `kid` 是本机安装签名密钥，`req_pub` 是本机安装公钥（供厂商回封授权）；
- 授权文件相反：`ekid`/`rid` 指向安装公钥，`kid` 指向厂商签发密钥。

**约束**：

- `header_len` 与实际一致；
- `kid`/`ekid` 必须在已知密钥表；
- `rid` 必须与接收方公钥指纹一致；
- `n` 不得重复（服务端/产品侧缓存最近 N 个）；
- `iat` 不得晚于接收方当前时间 + 5 分钟；
- `exp` 仅用于信封本身（可空，授权有效期在 payload 内）；
- header 是**可见元数据**：只放类型、算法、密钥 ID、接收方短指纹、时间、压缩参数；
  禁止放客户名、配额、金额等业务字段（那些在密文 payload 内）。

### 3.4 字段编码

| 类型 | 编码 |
|---|---|
| map | CBOR map，键按确定性顺序（RFC 8949 §4.2） |
| 字符串 | UTF-8 |
| 时间 | RFC3339 UTC 字符串，秒级 |
| 整数 | 最小宽度 |
| 字节 | CBOR byte string |
| 布尔/null | 标准 |
| 禁止 | 浮点（避免跨语言差异）、NaN、重复键、非最短整数 |

**确定性 CBOR** 等价于：

```text
- 最短编码；
- map 键排序（长度优先，再字节序）；
- 无标签/无不确定长度；
- 同一语义只有一种字节表示。
```

若实现成本高，可先用“固定字段顺序的 struct→CBOR”，但必须保证版本内唯一。

---

## 4. 密码算法与参数

| 项 | 选择 | 参数 |
|---|---|---|
| 序列化 | CBOR（确定性） | RFC 8949 |
| 摘要 | SM3 | 256 bit |
| 签名 | SM2 + SM3 | 原始 `r\|\|s` 64B，用户 ID 固定 |
| 内容加密 | SM4-GCM | 128 bit key，96 bit nonce，128 bit tag |
| 密钥封装 | SM2 加密 | C1C3C2，加密 16B CK |
| KDF（可选） | HKDF-SM3 | 用于口令保护/派生 |
| 压缩 | zstd（可选） | level 3；无依赖时用 flate |
| 填充 | ISO/IEC 7816-4 | `0x80` + `0x00` 到 256 倍数 |
| 校验 | CRC32C | Castagnoli，仅防误码 |
| 文本编码 | Base64url / Crockford Base32 | 默认 Base64url |
| 随机 | `crypto/rand` | CK 128 bit，nonce 96 bit |

### 4.1 域分隔

签名输入必须带域前缀，防止跨协议复用：

```text
License:
  "PLATS-LICENSE-SEALED-V1\0" ||
  fixed_header(24B, 含所有长度) ||
  header || wrapped || nonce || ciphertext

Request:
  "PLATS-REQUEST-SEALED-V1\0" ||
  fixed_header(24B, 含所有长度) ||
  header || wrapped || nonce || ciphertext
```

**为什么现在可以把长度放进签名**：

- v1 签名固定 64 字节，`sig_len` 在签名前已知；
- `header_len`/`wrapped_len`/`nonce_len`/`ct_len` 在加密与封装完成后已确定；
- 因此先构造最终固定头，再对整个信封签名，不存在循环依赖；
- `version/type/alg/flags` 与长度全部被签名覆盖，算法降级/类型混淆/长度重排都会失败。

**解析要求**：固定头长度必须与实际分段严格一致（无尾随字节），否则直接拒绝，
不进入解密流程。

### 4.2 AAD

```text
AAD = magic(4) || version(1) || type(1) || alg(1) || flags(1) || header
```

- AAD 不包含长度字段：`ct_len`/`wrapped_len` 只有加密/封装完成后才知道，
  加密时无法写入；长度由**签名**覆盖；
- 把版本、算法、压缩标志、接收方、时间、明文哈希等语义元数据绑定到密文；
- 改 header 任意字节 → GCM tag 失败 + 签名失败。

### 4.3 密钥封装

```text
CK = random(16)
wrapped = SM2_Encrypt(recipient_pub, CK)   // C1C3C2
```

- 授权：`recipient_pub = install_pub`；
- 申请：`recipient_pub = vendor_enc_pub`；
- 每次授权/申请使用新的 CK 和 nonce；
- **不重用** CK/nonce 组合；
- 不把 CK 写入数据库/日志。

### 4.4 签名

```text
sig = SM2_Sign(signer_priv,
        SM3(domain || fixed_header(24B) ||
            header || wrapped || nonce || ciphertext))
```

- 授权：`signer_priv = 厂商签发私钥`；
- 申请：`signer_priv = 本机安装私钥`；
- 签名覆盖整个信封（除 signature/CRC），包括所有长度字段；
- 任何替换/拼接/截断都会失败；
- 接收方先验签，再解密。

---

## 5. 文本封装（可读字符串）

### 5.1 默认：Base64url 紧凑格式

```text
PLIC1.<base64url(blob)>
PLRQ1.<base64url(blob)>
```

- Base64url：`A-Z a-z 0-9 - _`，无 `=` 填充；
- 解码时忽略空白与换行，容忍末尾 `=`；
- 单行，便于复制/粘贴/二维码；
- 文件可每 76 字符换行，解析时忽略空白；
- 最大文本长度 2 MiB（对应二进制 ≤1.5 MiB）。

示例（截断）：

```text
PLIC1.hQ3s7K2m9Q4x1A8bFz...
```

### 5.2 人工抄写：Crockford Base32

```text
PLIC1-7K2M-9Q4X-1A8B-...
```

- 字母表：`0123456789ABCDEFGHJKMNPQRSTVWXYZ`（去掉 I/L/O/U）；
- 每 5 字符一组，`-` 分隔；
- 解码时忽略 `-`/空白，`O→0`、`I/L→1`；
- 体积比 Base64 大约 20%，但适合电话/纸质传递。

### 5.3 PEM 风格文件（可选）

```text
-----BEGIN PLATS LICENSE-----
PLIC1.hQ3s7K2m...
...
-----END PLATS LICENSE-----
```

- 仅用于文件下载/邮件附件；
- 解析时忽略头尾与换行；
- 头尾不参与校验，不能作为安全边界。

### 5.4 前缀识别（禁止猜测）

| 前缀 | 格式 | 处理 |
|---|---|---|
| `PLIC1.` / `PLIC1-` | v3 密封授权 | 解密+验签 |
| `PLRQ1.` / `PLRQ1-` | v3 密封申请 | 解密+验签 |
| `2\|` | v2 明文单行 | 兼容路径 |
| `{` | v1/v2 JSON | 兼容路径 |
| 其他 | 未知 | 50018，禁止尝试解密 |

**不要**用“试解密是否成功”判断版本——那是错误预言机。

### 5.5 二进制与可读字符串的关系

```text
采集到的系统信息 / 授权 payload（内存中，明文）
        │ 确定性 CBOR
        ▼
     plaintext bytes（内存中，不落盘）
        │ 压缩 + 填充 + SM4-GCM
        ▼
   ciphertext（已是密文）
        │ 组装固定头 + 封装密钥 + 签名 + CRC
        ▼
   envelope.bin（二进制，仍是密文）  ──Base64url──▶  PLIC1.xxx（可读字符串）
```

- 二进制信封是**规范产物**；可读字符串只是它的 ASCII 封装；
- 两者都可交付：二进制适合文件，字符串适合复制/邮件/二维码/工单；
- **明文从不落盘**：系统信息与 payload 只在内存中完成 CBOR 后立即加密；
- 可选 `.plicbin`/`.plrqbin` 扩展名，内容就是 `envelope.bin`；
- 二进制与文本互转不改变安全性，二者都不是明文。

**本地二进制状态（可选）**：为避免每次重新采集硬件、并检测本地篡改，可保存
`<install_root>/data/install_state.bin`：

```text
{
  "schema": "plats-install-state/v1",
  "install_id": "...",
  "machine_code_hash": "SM3(machine_code)",
  "fp_version": 2,
  "components_hash": "SM3(规范化组件集合)",
  "last_request_nonce": "...",
  "updated_at": "...",
  "mac": "HMAC(本机派生密钥, 上述字段)"
}
```

- 只存哈希，不存原始序列号/主机名；
- 不含安装私钥（私钥在 OS 安全存储）；
- `mac` 用安装私钥或机器派生密钥，防止手改；
- 文件权限 `0600`，与数据目录同生命周期。

---

## 6. 明文结构（加密前的 CBOR）

### 6.1 申请文件 plaintext

```json
{
  "schema": "plats-request/v2",
  "install_id": "ins-7f3a9c1e",
  "machine_code": "A1B2...（64 hex）",
  "fp_version": 2,
  "hostname": "prod-01",
  "os": "linux",
  "arch": "amd64",
  "kernel": "5.15.0-xxx",
  "platform": "linux/amd64",
  "components": {
    "smbios": "SM3(...)",
    "board": "SM3(...)",
    "disk": "SM3(...)",
    "cpu": "SM3(...)",
    "macs": "SM3(sorted macs)"
  },
  "agent_version": "1.2.3",
  "created_at": "2026-12-01T00:00:00Z",
  "nonce": "c3d4...（128 bit）"
}
```

**隐私最小化**：

- 只上传哈希，不上传原始序列号/主板编号；
- 主机名可按客户要求脱敏（如 `prod-***`）；
- 不采集用户名、IP、业务数据；
- 如需原始信息排障，单独走加密通道，不写进申请文件。

### 6.2 授权文件 plaintext

与文档 02 的 v3 payload 一致：

```json
{
  "schema": "plats-license/v3",
  "license_id": "0193...",
  "license_key": "LIC-...",
  "nonce": "9f2c...",
  "product": "plats",
  "edition": "enterprise",
  "customer_id": "C-00123",
  "customer_name": "ACME",
  "machine_code": "A1B2...",
  "machine_fp_version": 2,
  "install_id": "ins-7f3a9c1e",
  "issued_at": "2026-12-01T00:00:00Z",
  "not_before": "2026-12-01T00:00:00Z",
  "expires_at": "2027-12-01T00:00:00Z",
  "grace_days": 7,
  "max_users": 200,
  "max_services": 4,
  "service_quotas": { "ssl_proxy": 10, "tcps_proxy": 5 },
  "modules": ["ssl_proxy", "tcps_proxy"],
  "features": { "audit_export": true },
  "limits": { "max_nodes": 3 },
  "issuer": "plats-license-center"
}
```

### 6.3 压缩与填充

```text
plain_len = len(plain)                 // CBOR 原始明文长度，写入 header.plen
if plain_len >= 512:
    compressed = zstd(plain)           // 或 flate
    flags.compressed = 1
else:
    compressed = plain
    flags.compressed = 0

body = ISO7816_4_Pad(compressed, block=256)
flags.padded = 1
```

- 压缩在加密前（安全）；
- 填充到 256 倍数，减少长度泄漏；
- `plen` 记录**压缩前原始明文长度**，用于解压上限与 `phash` 核对；
- 解填充由 ISO7816-4 规则自定界：去掉末尾 `0x00` 与最后一个 `0x80`；
- 解压前限制最大输出（`max_decompress_size`，默认 4MB），防压缩炸弹；
- 解压后长度必须等于 `plen`，且 `SM3(plain) == phash`，否则拒绝。

---

### 6.4 流转示例（示意，非真实密文）

以授权为例：

```text
1. payload（逻辑）
   {"license_id":"0193...","expires_at":"2027-12-01T00:00:00Z",
    "modules":["ssl_proxy"],"service_quotas":{"ssl_proxy":10},...}

2. 确定性 CBOR（十六进制前缀）
   a2 6a 7363 6865 6d61 ...   // map(2) "schema" ...

3. 压缩 + 填充
   zstd(cbor) → 0x28 b5 2f fd ... → ISO7816 填充到 256 倍数

4. header（CBOR）
   {"t":"license","v":1,"alg":"SM2-SM3+SM4-GCM",
    "kid":"lic-2026-01","rid":"A1B2C3D4...","comp":"zstd",...}

5. 固定头 + header + wrapped_key + nonce + ciphertext + signature + crc
   50 4c 49 43 01 01 01 03 00 7a 00 61 0c 00 46 00 00 03 18 ...
   |PLIC|v1|lic|flags|hlen|wlen|nlen|slen|ctlen|...

6. 文本
   PLIC1.hQ3s7K2m9Q4x1A8bFz3cD5eF6gH7jK8mN9pQ0rS1tU2vW3xY4zA...
```

申请文件同理，只是：

```text
plaintext = 系统信息 CBOR
wrapped_key 用「厂商加密公钥」封装
signature 用「本机安装私钥」
前缀 = PLRQ1.
```

**验收时可直接检查**：把 `PLIC1.` 后面的内容 Base64 解码，看到的应是
`50 4C 49 43` 开头的二进制，而不是 `license_key=` 或 `{`。

---

## 7. 密钥体系

| 密钥 | 用途 | 位置 | 轮换 |
|---|---|---|---|
| 厂商签发私钥 `lic-*` | 签授权 | HSM/签发机 | 1–2 年 |
| 厂商加密私钥 `enc-*` | 解申请 | HSM/签发机 | 1–2 年 |
| 厂商签名公钥 | 产品验签 | 产品内置/只读 | 随版本 |
| 厂商加密公钥 | 产品加密申请 | 产品内置/只读 | 随版本 |
| 本机安装私钥 `install-*` | 解授权、签申请 | OS 安全存储/TPM | 重装/换机 |
| 本机安装公钥 | 厂商加密授权 | 申请文件头 | 同上 |

### 7.1 安装密钥对

- 首次启动生成 SM2 密钥对；
- 私钥：
  - Windows：DPAPI + Credential Manager / CNG，优先 TPM；
  - Linux：TPM2 / kernel keyring / `0600` 文件 + 机器密钥加密；
  - macOS：Keychain；
  - 容器：持久卷 + Secret，禁止放临时层；
- 公钥指纹：`rid = SM3(pub)[:16]`（密钥身份）；
- 安装标识：`install_id = SM3("plats-install-v1", pub, machine_code)[:16]`（密钥 + 机器绑定）；
- 私钥丢失 → 旧授权无法解密 → 走换绑/重新签发；
- 重装系统 → 新安装密钥 → 必须重新签发（这是安全特性，不是缺陷）。

### 7.2 厂商加密密钥

- **必须与签名密钥分离**；
- 公钥可内置到产品，任何客户都能加密申请；
- 私钥只在签发端，用于解申请；
- 加密私钥泄露 → 历史申请可被解密，但不影响授权签名；轮换并通知。

### 7.3 不推荐：全局对称密钥

有些实现会把一个全局 AES/SM4 密钥写进产品，用来加解密所有 License。
这只能防“随手打开”，逆向者提取密钥后可解所有授权，**不能作为安全设计**。
如必须兼容无安装密钥的老环境，只能标记为“混淆模式”，并在 UI/文档中明确其局限。

---

## 8. Go 实现草案

### 8.1 包结构

```text
backend-go/pkg/licensecodec/
├─ codec.go        // 常量、Header、Envelope
├─ seal.go         // SealLicense / SealRequest
├─ open.go         // OpenLicense / OpenRequest
├─ armor.go        // Base64url / Base32 / PEM
├─ cbor.go         // 确定性 CBOR 编解码
├─ crypto.go       // SM2/SM3/SM4-GCM 适配（调 license_core）
├─ errors.go
└─ *_test.go
```

产品侧与签发侧**共用同一个包**，避免“签发用 A、验签用 B”。

### 8.2 核心类型

```go
const (
    MagicLicense = "PLIC"
    MagicRequest = "PLRQ"
    FormatV1     = 1
    TypeLicense  = 1
    TypeRequest  = 2
    AlgSM2SM3SM4 = 1
)

type Header struct {
    Type       string `cbor:"t"`
    Version    int    `cbor:"v"`
    Alg        string `cbor:"alg"`
    SignKid    string `cbor:"kid"`
    EncKid     string `cbor:"ekid"`
    Recipient  string `cbor:"rid"`
    LicenseID  string `cbor:"lid,omitempty"`
    Nonce      string `cbor:"n"`
    IssuedAt   string `cbor:"iat"`
    ExpiresAt  string `cbor:"exp,omitempty"`
    Comp       string `cbor:"comp"`
    PlainLen   int    `cbor:"plen"`
    PlainHash  string `cbor:"phash"`
    ReqPub     []byte `cbor:"req_pub,omitempty"`
}

type Envelope struct {
    Fixed      [24]byte
    Header     []byte
    WrappedKey []byte
    Nonce      [12]byte
    Ciphertext []byte
    Signature  []byte
    CRC        uint32
}
```

### 8.3 接口

```go
type Crypto interface {
    Sign(ctx context.Context, kid string, data []byte) ([]byte, error)
    Verify(ctx context.Context, kid string, data, sig []byte) (bool, error)
    Encrypt(ctx context.Context, recipientPub []byte, plain []byte) ([]byte, error)
    Decrypt(ctx context.Context, recipientKey string, wrapped []byte) ([]byte, error)
    SealAEAD(key, nonce, plain, aad []byte) ([]byte, error)
    OpenAEAD(key, nonce, ct, aad []byte) ([]byte, error)
    SM3(data []byte) []byte
}

func SealLicense(ctx context.Context, c Crypto, payload *LicensePayload,
    signKid string, recipientPub []byte) (string, error)

func OpenLicense(ctx context.Context, c Crypto, text string,
    installKeyID string, vendorPubByKid func(string) []byte) (*LicensePayload, error)

func SealRequest(ctx context.Context, c Crypto, info *SystemInfo,
    installSignKid string, installPrivKey string, vendorEncPub []byte) (string, error)

func OpenRequest(ctx context.Context, c Crypto, text string,
    vendorEncKeyID string) (*SystemInfo, error)
```

### 8.4 关键实现片段

```go
func SealLicense(ctx context.Context, c Crypto, p *LicensePayload,
    signKid string, recipientPub []byte) (string, error) {

    // 1. 确定性 CBOR
    plain, err := cbor.MarshalCanonical(p)
    if err != nil { return "", err }

    // 2. 压缩 + 填充
    body, comp, err := compressAndPad(plain)
    if err != nil { return "", err }
    flags := flagsFor(comp) // bit0=压缩, bit1=填充

    // 3. 内容密钥 + nonce
    ck := randomBytes(16)
    nonce := randomBytes(12)
    defer zero(ck)

    // 4. header
    h := Header{
        Type: "license", Version: 1, Alg: "SM2-SM3+SM4-GCM",
        SignKid: signKid, EncKid: "install-" + fingerprint(recipientPub),
        Recipient: fingerprint(recipientPub),
        LicenseID: p.LicenseID, Nonce: p.Nonce,
        IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt,
        Comp: comp, PlainLen: len(plain), PlainHash: hex(c.SM3(plain)),
    }
    header, err := cbor.MarshalCanonical(h)
    if err != nil { return "", err }

    // AAD：语义头 + header（长度在加密后才确定，故不放入 AAD）
    aad := aadFor(MagicLicense, TypeLicense, AlgSM2SM3SM4, header)

    // 5. SM4-GCM
    ct, err := c.SealAEAD(ck, nonce, body, aad)
    if err != nil { return "", err }

    // 6. 信封封装 CK
    wrapped, err := c.Encrypt(ctx, recipientPub, ck)
    if err != nil { return "", err }

    // 7. 所有长度已知（sig_len 固定 64），构造最终固定头
    fixed := buildFixed(MagicLicense, TypeLicense, AlgSM2SM3SM4, flags,
        len(header), len(wrapped), len(nonce), 64, len(ct))

    // 8. 签名覆盖完整固定头 + 信封（含所有长度字段）
    signInput := signInput("PLATS-LICENSE-SEALED-V1\x00",
        fixed[:], header, wrapped, nonce, ct)
    sig, err := c.Sign(ctx, signKid, signInput)
    if err != nil { return "", err }
    if len(sig) != 64 { return "", ErrSignature }

    // 9. 组装 + CRC + 文本
    blob := assemble(fixed, header, wrapped, nonce, ct, sig)
    return armorBase64("PLIC1.", blob), nil
}
```

> **顺序说明**：v1 签名固定 64 字节，因此 `sig_len` 在签名前已知；
> 先构造完整固定头，再对「固定头 + header + wrapped + nonce + ct」签名。
> 这样长度字段也被签名覆盖，不存在循环依赖。
> 解析时必须校验固定头长度与实际分段严格一致，否则拒绝。

```go
func OpenLicense(ctx context.Context, c Crypto, text string,
    installKeyID string, vendorPubByKid func(string) []byte) (*LicensePayload, error) {

    // 1. 解码文本（严格前缀，禁止猜）
    blob, err := dearmor(text, "PLIC1", 2<<20)
    if err != nil { return nil, ErrFormat }

    // 2. 解析固定头（带边界检查）
    env, err := parseEnvelope(blob)
    if err != nil { return nil, ErrFormat }
    if !bytes.Equal(env.Fixed[0:4], []byte(MagicLicense)) { return nil, ErrFormat }
    if env.Fixed[4] != FormatV1 { return nil, ErrVersion }

    // 3. CRC（误码，不替代签名）
    if !crcOK(blob) { return nil, ErrFormat }

    // 4. header
    var h Header
    if err := cbor.UnmarshalCanonical(env.Header, &h); err != nil { return nil, ErrFormat }
    if h.Type != "license" { return nil, ErrFormat }
    if h.Alg != "SM2-SM3+SM4-GCM" { return nil, ErrFormat }
    if env.Fixed[5] != TypeLicense { return nil, ErrFormat }
    if flagsFromFixed(env.Fixed) != flagsFor(h.Comp) { return nil, ErrFormat }

    // 5. 验签（解密之前）
    pub := vendorPubByKid(h.SignKid)
    if pub == nil { return nil, ErrUnknownKid }
    if ok, _ := c.Verify(ctx, h.SignKid, env.SignInput(), env.Signature); !ok {
        return nil, ErrSignature
    }

    // 6. 解 CK
    ck, err := c.Decrypt(ctx, installKeyID, env.WrappedKey)
    if err != nil { return nil, ErrDecrypt }

    // 7. AEAD
    body, err := c.OpenAEAD(ck, env.Nonce[:], env.Ciphertext, env.AAD())
    if err != nil { return nil, ErrDecrypt }

    // 8. 去填充/解压/CBOR
    plain, err := unpadAndDecompress(body, h.Comp, h.PlainLen)
    if err != nil { return nil, ErrFormat }
    if len(plain) != h.PlainLen { return nil, ErrFormat }
    if hex(c.SM3(plain)) != h.PlainHash { return nil, ErrFormat }

    var p LicensePayload
    if err := cbor.UnmarshalCanonical(plain, &p); err != nil { return nil, ErrFormat }

    // 9. 字段与绑定校验
    if err := p.Validate(); err != nil { return nil, err }
    if !recipientMatches(h.Recipient, installKeyID) { return nil, ErrRecipient }
    if p.InstallID != "" && p.InstallID != installIDFromKey(installKeyID) {
        return nil, ErrRecipient
    }
    if p.MachineCode != "" && p.MachineCode != currentMachineCode() {
        return nil, ErrMachineMismatch
    }
    return &p, nil
}
```

### 8.5 Crypto 实现

> **实现顺序以 `doc/licence/stage1/01-license_core设计说明.md` 为准**：
> `license_core` 只提供 sign/verify、sm2-encrypt/decrypt、aead-seal/open 等原语；
> 信封由 Go `licensecodec` 组装。下文的 `seal/open` 只是高层命令草案，不是最终接口。

建议扩展现有 `license_core`（Tongsuo），不要在产品里再引入第二套密码库：

```bash
license_core seal   --type license --sign-key ... --recipient-pub ... --sig-format raw64 --in - --out -
license_core open   --type license --verify-pub ... --recipient-key ... --in - --out -
license_core enc    --pub ... --in - --out -      # SM2 加密 CK
license_core dec    --key ... --in - --out -
```

- 签名必须固定 64 字节（`r||s`），拒绝 DER 可变长输出；
- 密钥、明文走 stdin/临时文件，参数不带敏感内容；
- 退出码语义化；
- 所有长度/版本在 `license_core` 内再次校验；
- 错误信息不区分“密钥错/密文错”（防预言机）。

---

## 9. 安全分析

### 9.1 攻击矩阵

| 攻击 | 结果 | 说明 |
|---|---|---|
| Base64 解码查看 | 只见二进制/密文 | 无明文 |
| 改 header/到期/配额 | 验签失败 / GCM 失败 | 签名+AEAD |
| 改密文任意字节 | 验签失败 / GCM tag 失败 | 先验签 |
| 拼接两份授权 | 签名失败 | 签名覆盖全信封 |
| 拿到别人的 `.plic` | 无法解密 | CK 用对方安装公钥封装 |
| 把 `.plic` 复制到另一台机器 | 解密失败/绑定失败 | 安装私钥不同 + install_id 绑定 |
| 重放旧 `.plic` | 状态/到期/服务端水位拒绝 | 非纯密码学 |
| 伪造申请 | 需安装私钥；但可自建密钥对 | 厂商仍需人工审核订单 |
| 改申请内容 | 安装签名失败 | 全信封签名 |
| 提取产品内公钥 | 无影响 | 公钥本可公开 |
| 提取安装私钥 | 可解本机授权 | root/TPM 边界；本机授权本就可用 |
| 提取厂商加密私钥 | 可解历史申请 | 与签名私钥分离，轮换 |
| 降级到明文 v2 | 由配置拒绝 | `allow_plaintext_v2=false` |
| 压缩炸弹 | 解压上限拒绝 | 限制输出 |
| 长度侧信道 | 填充到 256 倍数 | 降低泄漏 |
| 错误预言机 | 统一错误 + 先验签 | 不泄露原因 |

### 9.2 机密性的真实边界

- **对旁观者/其他客户**：授权内容和申请中的系统信息不可读；
- **对被授权客户本人**：他持有安装私钥，可以解出自己的授权内容（他本来就知道自己的合同）；
- **对 root/逆向者**：可从软件安全存储提取安装私钥，但只能解本机授权；无法伪造厂商签名；
- **对厂商**：申请可解，因为要签发；申请中的系统信息应按最小化采集。

**申请签名的边界**：安装私钥签名证明"申请内容由持有该私钥的一方生成且未被改动"，
但攻击者可以自己生成一对安装密钥并伪造一份申请。签发端仍必须通过**订单/合同/人工核对**
确认机器指纹与客户环境一致；高安全场景可增加 TPM Quote/Attestation，把安装公钥
与真实硬件背书绑定，而不是只信任申请里的 `machine_code`。

**不要宣称**“客户永远看不到自己的 License 内容”。这是密码学上不成立的。

### 9.3 完整性 vs 机密性

| 需求 | 旧方案 | 新方案 |
|---|---|---|
| 防篡改 | SM2 签名 ✅ | SM2 签名 + GCM ✅ |
| 防查看 | ❌ | SM4-GCM + SM2 信封 ✅ |
| 防复制到别的机器 | 机器码 ✅ | 安装私钥 + 机器码 ✅ |
| 防重放 | 部分 | nonce + 接收方 + 服务端水位 ✅ |
| 可审计 | 明文可读 | 提供 `inspect` 工具（授权/脱敏） |

---

## 10. 兼容与迁移

### 10.1 版本识别

```text
PLIC1. / PLIC1-   → v3 sealed license（新）
PLRQ1. / PLRQ1-   → v3 sealed request（新）
2|                → v2 plaintext license（旧）
{                 → v1/v2 JSON（旧）
其他              → 50018
```

### 10.2 迁移步骤

1. **先发产品**：支持 v2 + v3 sealed，默认 `allow_plaintext_v2=true`；
2. **再发签发端**：新签发默认 sealed，旧授权继续可下载 v2；
3. **客户续期**：自然迁移到 sealed；
4. **关闭明文**：存量到期后 `allow_plaintext_v2=false`；
5. **下线 v1 HMAC**：`allow_v1=false`；
6. **保留只读工具**：用于排障/审计，不参与运行时。

### 10.3 文件扩展名

| 类型 | 扩展名 | MIME |
|---|---|---|
| 密封授权（文本） | `.plic` | `application/vnd.plats.license+text` |
| 密封申请（文本） | `.plrq` | `application/vnd.plats.request+text` |
| 密封授权（二进制） | `.plicbin` | `application/vnd.plats.license` |
| 密封申请（二进制） | `.plrqbin` | `application/vnd.plats.request` |
| 旧授权 | `.lic` | `application/octet-stream` |
| 旧申请 | `.txt` | `text/plain` |

### 10.4 工具

```bash
# 厂商侧查看申请（需加密私钥）
license-tool request inspect --in request.plrq

# 厂商侧查看已签发授权（需 install 公钥？不需要；可用签发存根）
license-tool license inspect --in license.plic --stub license_server.db

# 产品侧诊断（脱敏）
license-tool license inspect --in license.plic --redact
```

- `inspect` 只读，不导入、不改变状态；
- 输出默认脱敏（客户名、配额可显示；机器码短码）；
- 需要完整信息时显式 `--full` + 权限。

---

## 11. 界面与交互

### 11.1 客户端

- 下载申请文件：`.plrq`，显示"已加密，仅供应商可读"；
- 导入授权：支持 `.plic` 文件/粘贴 `PLIC1.` 字符串；
- 导入前本地解密+验签，显示授权摘要；
- 显示"密封授权"徽标；
- 错误只显示"授权文件无效或与本机不匹配"，详细原因写审计。

### 11.2 签发中心

- 上传/粘贴 `.plrq` 后自动解密，显示主机信息（脱敏）；
- 签发结果提供 `.plic` 下载 + 可复制字符串；
- 可选"同时生成旧版 .lic（兼容）"开关；
- 显示接收方安装指纹，提示"该授权只能由该安装解密"；
- 重新签发时若安装公钥变化，提示需换绑。

### 11.3 文案

```text
本申请文件已加密，仅供应商可解密。
请通过邮件/工单上传 .plrq 文件，不要手工修改内容。
```

```text
该授权已绑定本机安装密钥（A1B2C3D4）。
复制到其他机器将无法解密。
```

---

## 12. 错误码（新增）

| 码 | 名称 | HTTP | 含义 |
|---|---|---|---|
| 50025 | LicenseSealedFormatInvalid | 400 | 密封格式/长度/magic 非法 |
| 50026 | LicenseDecryptFailed | 400 | 解密失败（密钥不符/损坏） |
| 50027 | LicenseRecipientMismatch | 403 | 接收方指纹不匹配 |
| 50028 | LicenseCodecFailed | 400 | 压缩/填充/CBOR 失败 |
| 50029 | LicenseRequestSignatureInvalid | 400 | 申请签名无效 |

**统一文案**：对外只返回“授权文件无效或与本机不匹配”，详细码仅审计/日志。

---

## 13. 测试

### 13.1 单元

| 编号 | 用例 | 期望 |
|---|---|---|
| E-01 | Seal→Open 往返 | 字段完全一致 |
| E-02 | 改 header 1 字节 | 签名失败 |
| E-03 | 改密文 1 字节 | 签名/GCM 失败 |
| E-04 | 改签名 1 字节 | 失败 |
| E-05 | 换接收方公钥 | 解密失败 |
| E-06 | 换安装私钥 | 解密失败 |
| E-07 | 截断/超长长度字段 | 拒绝，不 OOM |
| E-08 | 压缩炸弹 | 解压上限拒绝 |
| E-09 | 非确定性 CBOR | 拒绝/规范化 |
| E-10 | 重复 nonce | 拒绝 |
| E-11 | 未知 kid/ekid | 50019 |
| E-12 | 错误前缀 | 50018 |
| E-13 | 明文 v2 兼容 | 正常 |
| E-14 | Base32 人工抄写 | 正常 |
| E-15 | 换行/空格/PEM | 正常 |
| E-16 | CRC 错 | 拒绝 |
| E-17 | 超大文件 | 拒绝 |
| E-18 | 并发 Open | 无竞态 |

### 13.2 集成

- 申请：产品生成 `.plrq` → 签发端解出 → 信息一致；
- 授权：签发端生成 `.plic` → 产品解出 → 导入成功；
- 换绑：新安装公钥 → 旧 `.plic` 无法解 → 重新签发成功；
- 跨版本：v2/v3 混合导入；
- 时间：密封不影响文档 06 的时钟判定。

### 13.3 Fuzz

```text
FuzzOpenLicense: 随机字节/随机长度/随机前缀
FuzzOpenRequest
FuzzCBOR
FuzzArmor
```

目标：不 panic、不 OOM、不越界、错误可控。

---

## 14. 性能

| 项 | 目标 |
|---|---|
| Seal | < 20ms（不含进程启动） |
| Open | < 30ms（含验签/解密） |
| 文本大小 | 1KB payload → 约 1.4–2KB 文本 |
| 内存 | 严格上限，流式解析 |
| 并发 | 无全局锁；Crypto 可并发 |

**优化**：

- 验签结果按 `blob_sha256` 缓存；
- 解压/解密只在导入/启动时做，不要每请求做；
- `license_core` 子进程调用可合并/常驻，避免每次 fork。

---

## 15. 实施计划

| 阶段 | 内容 |
|---|---|
| P0 | `licensecodec` 包：CBOR、Base64url、固定头、CRC；单元测试 |
| P0 | 扩展 `license_core`：SM4-GCM、SM2 enc/dec、seal/open |
| P0 | 安装密钥对生成/存储（先文件 0600，后 TPM） |
| P1 | 申请文件 `.plrq` 生成/解析 |
| P1 | 授权文件 `.plic` 签发/导入 |
| P1 | 产品兼容 v2/v3，配置开关 |
| P2 | Base32/PEM、inspect 工具、UI |
| P2 | 密钥轮换、旧明文下线、fuzz/渗透 |

---

## 16. 验收标准

- [ ] `.plrq`/`.plic` 中不出现可读的 `license_key=`、`expires_at=`、主机名
- [ ] Base64 解码后仍是密文，不是 CBOR 明文
- [ ] 改任意字节 → 验签/GCM 失败
- [ ] 复制到另一台机器 → 解密失败
- [ ] `install_id` 同时绑定安装公钥与 `machine_code`
- [ ] 申请文件只有厂商能解
- [ ] 安装私钥不出安全存储，不进日志
- [ ] 先验签后解密
- [ ] 长度/解压上限生效，fuzz 不崩溃
- [ ] v2 旧文件仍可导入（迁移期）
- [ ] 错误信息不泄漏密钥/明文
- [ ] 文档 06 的时间/状态逻辑不受封装影响
- [ ] 签发端与产品端共用同一 codec

---

## 17. 与文档 02 的关系

- 文档 02 定义**授权语义与字段**；
- 本文定义**这些字段如何变成不可读、可传递、可验证的字符串**；
- v3-sealed 的 plaintext 就是文档 02 的 v3 payload；
- v2 明文格式保留为兼容路径，不再作为新签发默认；
- 时间水位、模块、配额等运行时逻辑不变。

---

## 18. 最终结论

```text
明文 License 的问题不是“能不能改”（签名已经能防），
而是“谁都能看”和“字段结构暴露攻击面”。

本方案：
  确定性 CBOR         → 紧凑、无歧义
  SM4-GCM             → 内容机密性 + 完整性
  SM2 信封            → 只有目标安装/厂商能解
  SM2-SM3 签名        → 真实性、不可否认
  CRC32C              → 误码检测
  Base64url/Base32    → 可复制、可粘贴、可人工抄写

结果：
  下载到的是 PLIC1.xxxx / PLRQ1.xxxx 可读字符串，
  看不到授权字段与系统信息；
  只有目标机器能解出授权，只有厂商能解出申请；
  任意篡改都会失败；复制到别的机器无法使用。
```