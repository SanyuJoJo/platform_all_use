# 01 · license_core 完整设计说明

> `license_core` 是 License 体系里**唯一执行国密运算**的程序：
> 厂商版负责签发/加密，产品版负责验签/解封。
>
> 设计原则：
>
> 1. **一个程序、一套算法**：签发与验签共用同一份 SM2/SM3/SM4 实现，避免“签发用 A、验签用 B”漂移。
> 2. **不做业务解析**：不解析客户名、模块、配额等业务 JSON；只处理字节与最小元数据。
> 3. **私钥只用不存**：私钥通过路径传入，进程内加载后即用即释放；不写日志、不写数据库。
> 4. **离线可用**：所有命令不访问网络。
> 5. **产品版无签发能力**：产品包内只有公钥；`sign/token-sign/crl-sign` 因缺少私钥而失败。

---

## 1. 定位与边界

### 1.1 它是什么

- 一个命令行程序，输入/输出均为二进制或十六进制；
- 提供 SM2 签名/验签、SM2 加解密、SM4-GCM、SM3；
- 为 `licensecodec`（Go）提供密码原语；
- 为时间令牌、CRL 提供带域分隔的签名/验签封装。

### 1.2 它不是什么

- 不负责 CBOR 编解码；
- 不负责信封组装/拆分（由 Go `licensecodec` 做）；
- 不负责 License 业务校验（有效期、模块、配额由 Go 做）；
- 不访问数据库、不访问网络；
- 不保存私钥、不生成“默认密钥”。

### 1.3 两个版本

| 版本 | 包含 | 部署 | 能力 |
|---|---|---|---|
| 厂商版 | 私钥文件/HSM 引用、签发脚本 | 厂商内网/离线签发机 | 全部命令 |
| 产品版 | 仅公钥 | 随产品分发到客户 | verify/open/decrypt 等公钥操作 |

> 同一份源码；产品版只是**没有私钥**。即使客户拿到产品版二进制，也无法签发。

---

## 2. 命令集

### 2.1 通用约定

```text
license_core <command> [options]
```

- `--in -` 表示从 stdin 读取；`--out -` 表示写 stdout；
- 未指定 `--out` 时，二进制结果写 stdout；
- 文本错误只写 stderr，**不包含明文、密钥、AAD 内容**；
- 所有长度都有上限，超限直接拒绝；
- 命令成功退出码 0，失败见第 4 节；
- 不读取环境变量中的密钥；密钥只能通过路径或 stdin 传入。

### 2.2 命令清单

| 命令 | 用途 | 需要私钥 | 典型使用方 |
|---|---|---|---|
| `version` | 打印版本/算法/构建信息 | 否 | 双方 |
| `selftest` | 启动自检（签名/验签/加解密） | 否 | 双方 |
| `keygen` | 生成 SM2 密钥对（签发/时间/CRL/安装密钥） | 否（生成新密钥） | 厂商 + 客户安装密钥 |
| `sign` | SM2-SM3 签名 | 是 | 厂商 |
| `verify` | SM2-SM3 验签 | 否 | 双方 |
| `sm2-encrypt` | SM2 加密（封装内容密钥） | 否（用公钥） | 厂商 |
| `sm2-decrypt` | SM2 解密（取出内容密钥） | 是（安装私钥） | 客户 |
| `aead-seal` | SM4-GCM 加密 | 否（用内容密钥） | 厂商 |
| `aead-open` | SM4-GCM 解密 | 否（用内容密钥） | 客户 |
| `token-sign` | 时间令牌签名（带域分隔） | 是 | 厂商（在线增强） |
| `token-verify` | 时间令牌验签 | 否 | 客户 |
| `crl-sign` | CRL 签名（带域分隔） | 是 | 厂商 |
| `crl-verify` | CRL 验签 | 否 | 客户（可选） |

> **不做 `seal/open` 单体命令**：信封由 Go `licensecodec` 组装/拆分，
> `license_core` 只提供原语。这样 C 代码不需要理解 CBOR/业务字段，攻击面更小。
> 如果后续需要给运维提供“一把梭”工具，可在 Go 侧封装 `license-tool seal`。

---

## 3. 每个命令的输入输出

### 3.1 `version`

```bash
license_core version
```

stdout：

```json
{
  "program": "license_core",
  "version": "1.0.0",
  "crypto": "Tongsuo/OpenSSL",
  "algorithms": ["SM2", "SM3", "SM4-GCM"],
  "sig_format": "raw64",
  "max_input": 2097152
}
```

用途：Go 侧启动时握手，版本不兼容直接拒绝。

### 3.2 `selftest`

```bash
license_core selftest
```

自检内容：

1. 生成临时 SM2 密钥对（内存）；
2. 对固定样本签名并验签；
3. 篡改样本必须验签失败；
4. SM4-GCM 加密/解密往返；
5. SM2 加密/解密往返；
6. 清理临时内存。

stdout 只输出一行 `selftest OK`，其余细节写 stderr。

### 3.3 `keygen`

```bash
license_core keygen --out /secure/license_priv.pem \
                    --pub-out /secure/license_pub.pem \
                    [--force]
```

- 私钥 PEM，权限 `0600`；
- 公钥 PEM，权限 `0644`；
- **已存在时默认拒绝覆盖**；`--force` 必须显式，且写审计；
- **License 签发密钥**只允许在厂商离线签发机生成；
- **安装密钥**由客户机器首启生成，输出到本机安全存储，绝不作为签发私钥；
- 生成后登记 `kid`、`public_key_sha256`、负责人、生成时间。

> 私钥唯一性：一把签发私钥对应一个 `kid`。不允许“每台签发机各生成一把”
> 再混用；需要多实例时共享同一把私钥（HSM/受控文件），或者只保留一个签发实例。

### 3.4 `sign`

```bash
license_core sign --key /secure/license_priv.pem \
                  --in - --out - \
                  [--id <hex>] \
                  [--sig-format raw64|der]
```

- 默认 `raw64`：输出 64 字节 `r||s`；
- 输入是**已经带域分隔和固定头的完整签名输入**（由 Go 组装）；
- `--id` 为 SM2 用户 ID（hex），不传则用 Tongsuo 默认；
- 签名输入不落盘；临时文件（如有）`0600` 且用后即删。

### 3.5 `verify`

```bash
license_core verify --pub /secure/license_pub.pem \
                    --in - --sig /path/sig.bin \
                    [--id <hex>] \
                    [--sig-format raw64|der]
```

- 成功退出 0；
- 签名不匹配退出 5；
- 公钥/格式错误退出 2/3；
- **错误信息不区分“签名错/密钥错/数据错”的细节**，只给稳定退出码。

### 3.6 `sm2-encrypt`

```bash
license_core sm2-encrypt --pub /secure/license_pub.pem \
                         --in - --out -
```

- 输入：16 字节内容密钥（CK）；
- 输出：Tongsuo `EVP_PKEY_encrypt` 的密文（当前为 ASN.1 DER；Go 视为不透明 blob）；
- 每次加密使用新的随机数；
- 只允许 16/24/32 字节的对称密钥输入，其它长度拒绝。

### 3.7 `sm2-decrypt`

```bash
license_core sm2-decrypt --key /secure/install_priv.pem \
                         --in - --out -
```

- 输入：Tongsuo `EVP_PKEY_encrypt` 的密文（ASN.1 DER）；
- 输出：CK；
- 解密失败退出 8；
- 不输出“填充是否正确”等细节，防预言机。

### 3.8 `aead-seal` / `aead-open`

```bash
license_core aead-seal --key-file /tmp/ck.bin \
                       --nonce 00112233445566778899aabb \
                       --aad-file /tmp/aad.bin \
                       --in - --out -

license_core aead-open --key-file /tmp/ck.bin \
                       --nonce 00112233445566778899aabb \
                       --aad-file /tmp/aad.bin \
                       --in - --out -
```

- 算法：SM4-128-GCM；
- `--key-file`：16 字节二进制，权限 `0600`，用后删除；
- `--nonce`：24 个 hex 字符（12 字节），非机密，可走 argv；
- `--aad-file` 或 `--aad-hex`：AAD 不写 argv 时用文件；
- 输出：`ciphertext || tag(16B)`；
- 解密失败统一退出 6，不区分 tag/长度/密钥。

### 3.9 `token-sign` / `token-verify`

```bash
license_core token-sign --key /secure/time_priv.pem --in - --out -
license_core token-verify --pub /secure/time_pub.pem --in - --sig /path/token.sig
```

- 内部固定域前缀：`PLATS-TIME-TOKEN-V1\0`；
- 输入是令牌的 canonical 字节（由 Go 序列化）；
- 输出 64 字节 raw 签名；
- 与 License 签名使用不同密钥、不同域，防止跨协议复用。

### 3.10 `crl-sign` / `crl-verify`

```bash
license_core crl-sign --key /secure/crl_priv.pem --in - --out -
license_core crl-verify --pub /secure/crl_pub.pem --in - --sig /path/crl.sig
```

- 域前缀：`PLATS-CRL-V1\0`；
- 输入是 CRL canonical 字节；
- 可选与签发私钥共用，但推荐独立 `kid=crl-*`。

---

## 4. 退出码

| 码 | 含义 |
|---|---|
| 0 | 成功/验签通过 |
| 1 | 参数错误 |
| 2 | 密钥加载失败 |
| 3 | 签名格式/长度错误 |
| 4 | IO 错误/输入超限 |
| 5 | 验签未通过 |
| 6 | AEAD 解密失败 |
| 7 | 加密失败 |
| 8 | SM2 解密失败 |
| 9 | 密码库内部错误 |

Go 侧映射：

| 退出码 | Go 错误 |
|---|---|
| 2/9 | `CodeCoreUnavailable`（配置/环境问题） |
| 3 | `CodeSignatureFailed`（格式） |
| 5 | `CodeSignatureFailed`（验签失败） |
| 6/8 | `CodeLicenseDecryptFailed`（统一外显“文件无效或与本机不匹配”） |
| 4 | `CodeLicenseInvalidFile` / `CodeInternal` |

---

## 5. 密钥与算法

| 项 | 选择 |
|---|---|
| 签名 | SM2 + SM3，raw `r||s` 64B |
| 摘要 | SM3 |
| 内容加密 | SM4-128-GCM，96-bit nonce，128-bit tag |
| 密钥封装 | SM2 `EVP_PKEY_encrypt`（ASN.1 DER，不透明 blob） |
| 随机 | `RAND_bytes` / `crypto/rand` |
| 填充 | ISO/IEC 7816-4（仅信封明文） |
| 压缩 | zstd/flate（Go 侧） |
| 校验 | CRC32C（仅误码） |
| 编码 | Base64url / Crockford Base32（Go 侧） |

### 5.1 密钥清单

| 密钥 | 用途 | 位置 | 是否随产品 |
|---|---|---|---|
| 签发私钥 `lic-*` | 签 License | 厂商服务端/离线机 | 否 |
| 签发公钥 | 验 License | 产品内置 | 是 |
| 厂商加密私钥 `enc-*` | 解申请 | 厂商服务端 | 否 |
| 厂商加密公钥 | 加密申请 | 产品内置 | 是 |
| 时间令牌私钥/公钥 | 签/验时间 | 厂商/产品 | 私钥否 |
| CRL 私钥/公钥 | 签/验 CRL | 厂商/产品 | 私钥否 |
| 安装私钥 | 解授权、签申请 | 客户 OS 安全存储 | 本机 |
| 安装公钥 | 厂商封装授权 | 申请文件/签发存根 | 公开 |

### 5.2 私钥唯一性

- `kid` 唯一：一个 `kid` 只对应一把私钥；
- 不允许同一 `kid` 在多台机器上各生成一把；
- 多签发实例必须共享同一密钥源（HSM/受控挂载），或只保留一个签发实例；
- 轮换时新增 `kid`，旧公钥保留至少一个产品大版本；
- 私钥文件权限 `0600`、独立账户、磁盘加密、离线备份；
- 产品包构建后扫描：不得出现 `PRIVATE KEY`、`license_priv`、私钥 hex。

---

## 6. 信封组装（由 Go 完成）

`license_core` 只提供原语。完整信封格式见
`doc/licence/11-License二进制封装与可读字符串.md`。Stage 1 固定如下顺序：

```text
1. plaintext = CBOR(payload)
2. body = compress + pad(plaintext)
3. CK = random(16); nonce = random(12)
4. AAD = magic || version || type || alg || flags || header
5. ct = aead-seal(CK, nonce, body, AAD)
6. wrapped = sm2-encrypt(recipient_pub, CK)
7. fixed = buildFixed(所有长度, sig_len=64)
8. signInput = domain || fixed || header || wrapped || nonce || ct
9. sig = sign(sign_key, signInput)      // raw64
10. blob = fixed || header || wrapped || nonce || ct || sig || crc32c
11. text = "PLIC1." || base64url(blob)
```

打开顺序：

```text
1. 识别 PLIC1/PLRQ1，Base64 解码
2. 解析固定头，校验长度/magic/version/type/alg/flags/sig_len=64
3. 拆 header/wrapped/nonce/ct/sig，校验无尾随字节
4. 校验 CRC32C
5. CBOR 解 header，检查 kid/ekid/rid/comp
6. verify(厂商公钥, 整个信封签名)     // 解密之前
7. CK = sm2-decrypt(安装私钥, wrapped)
8. body = aead-open(CK, nonce, ct, AAD)
9. 去填充/解压，校验 plen/phash
10. CBOR 解 payload，校验字段/绑定/时间/吊销
```

**顺序不可调换**：先验签，再解密。

---

## 7. 安全加固

### 7.1 输入

- 所有长度字段先校验上限，再分配内存；
- 拒绝整数溢出、负数、超长 header；
- 拒绝尾随字节；
- 解压前限制最大输出（默认 4 MiB）；
- 不信任 Base64 前的任何“格式提示”。

### 7.2 密钥与内存

- 私钥只在进程内加载，使用后 `EVP_PKEY_free`；
- CK、明文缓冲区用后清零（`OPENSSL_cleanse`）；
- 临时文件 `0600`，`defer` 删除；
- 不把密钥/明文写入日志、argv、环境变量。

### 7.3 错误与侧信道

- 验签失败、解密失败、tag 失败都返回统一错误；
- 不打印“第几个字节不匹配”；
- 比较使用密码库常量时间实现；
- 不接受用户可控的 `--id` 以外的算法参数（算法固定）。

### 7.4 防误用

- `sign`/`token-sign`/`crl-sign` 在私钥不存在时直接失败；
- 产品版构建可通过编译开关移除签发类命令（保留 `keygen` 用于安装密钥，可选）；
- `keygen` 默认不覆盖已有私钥；
- 启动时 `selftest`，失败拒绝服务。

---

## 8. 构建与部署

### 8.1 构建

```bash
cd core/src/tool
make license_core
```

- 依赖 Tongsuo（`libcrypto`/`libssl`）；
- Linux 使用相对 RPATH：`$ORIGIN/../libs/tongsuo/libs`；
- Windows 交叉编译需单独验证（当前主目标 Linux）；
- 产物放 `core/src/tool/bin/license_core`，部署到 `<install_root>/core/bin/license_core`。

### 8.2 厂商版与产品版

```text
厂商版：license_core + license_priv.pem + time_priv.pem + crl_priv.pem
产品版：license_core + license_pub.pem + time_pub.pem + crl_pub.pem
```

- 私钥目录不进入安装包；
- 产品构建后执行 `strings`/二进制扫描，确认无私钥；
- 厂商签发机不对外网开放。

### 8.3 自检与监控

- 启动时 `license_core selftest`；
- 每次签发前 `verify` 自检产物；
- 记录退出码分布，异常升高告警；
- 私钥文件 mtime/权限变化告警。

---

## 9. Go 集成

### 9.1 接口

```go
type Crypto interface {
    Sign(ctx context.Context, kid string, data []byte) ([]byte, error)
    Verify(ctx context.Context, kid string, data, sig []byte) (bool, error)
    Encrypt(ctx context.Context, recipientPub []byte, plain []byte) ([]byte, error)
    Decrypt(ctx context.Context, installKeyID string, wrapped []byte) ([]byte, error)
    SealAEAD(key, nonce, plain, aad []byte) ([]byte, error)
    OpenAEAD(key, nonce, ct, aad []byte) ([]byte, error)
    SM3(data []byte) []byte
}
```

- 实现：`pkg/licensecodec.CoreCrypto`，内部 `exec.CommandContext` 调用 `license_core`；
- 超时：验签 5s、签名 10s、解封 5s；
- 不使用 shell，不拼字符串；
- stderr 只作日志，不进入用户可见错误；
- 退出码映射为稳定错误码。

### 9.2 启动握手

1. `license_core version`；
2. 校验 `sig_format=raw64`；
3. `selftest`；
4. 校验公钥可读；
5. 失败则 License 功能不可用（fail-closed），但产品可启动以便导入/排障。

---

## 10. 测试矩阵

| 编号 | 用例 | 期望 |
|---|---|---|
| C-01 | sign→verify 往返 | 通过 |
| C-02 | 改 1 字节 | 退出 5 |
| C-03 | 错公钥 | 退出 5/2 |
| C-04 | DER 签名传入 raw 模式 | 退出 3 |
| C-05 | sm2-encrypt→decrypt | CK 一致 |
| C-06 | 错安装私钥 | 退出 8 |
| C-07 | aead-seal→open | 明文一致 |
| C-08 | 改 tag/ct/AAD | 退出 6 |
| C-09 | 超长输入 | 退出 4，不 OOM |
| C-10 | 截断信封 | 拒绝 |
| C-11 | keygen 已存在 | 拒绝 |
| C-12 | 产品版执行 sign | 私钥缺失，退出 2 |
| C-13 | token 域与 license 域混用 | 验签失败 |
| C-14 | CRL 域与 license 域混用 | 验签失败 |
| C-15 | selftest | 通过 |
| C-16 | 并发调用 | 无竞态/临时文件冲突 |
| C-17 | 私钥/明文不出现在 stderr | 扫描通过 |
| C-18 | 二进制扫描 | 无 `PRIVATE KEY` |

---

## 11. 与文档 11 的差异

`doc/licence/11-License二进制封装与可读字符串.md` 中曾出现 `license_core seal/open` 的高层命令草案。
Stage 1 做如下收敛：

| 项 | 文档 11 草案 | Stage 1 |
|---|---|---|
| 信封组装 | 可能在 C 中完成 | **由 Go `licensecodec` 完成** |
| C 命令 | `seal/open` 单体 | **原语**：sign/verify、sm2-encrypt/decrypt、aead-seal/open |
| CBOR | C 可能解析 | C **不解析 CBOR**，只处理字节 |
| 签名格式 | DER/raw 未定 | **固定 raw64** |
| 时间令牌/CRL | 未细化 | 增加带域分隔的 token/crl 命令 |

原因：

- C 只做密码运算，攻击面更小；
- CBOR/业务字段留在 Go，便于测试与演进；
- 原语可被时间令牌、CRL、申请文件复用。

> 若运维需要“一把梭”工具，应在 Go 侧提供 `license-tool seal/open`，内部调用原语，
> 不要把这些逻辑塞进 C。

