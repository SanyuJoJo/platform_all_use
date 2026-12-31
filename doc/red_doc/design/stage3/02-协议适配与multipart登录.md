# 02 协议适配与 multipart 登录

> 目标：把 Round 1 的“真实请求格式/加密/随机数”固化为平台能力：能抓、能改、能重放、能从零生成。
> 对应功能：PRO-01~PRO-08。登录宏见 stage2 `03`，Repeater 见 stage2 `04`。

---

## 1. Round 1 事实

真实登录请求：

```http
POST /login/login HTTP/1.1
Host: 10.100.61.210
Content-Type: multipart/form-data; boundary=----WebKitFormBoundary5oPwJGPSwcQ5hzhV
Cookie: JSESSIONID=<redacted>
AuthToken:
X-Infosec-RemoteManager-Id:

------WebKitFormBoundary...
Content-Disposition: form-data; name="userName"

<RSA(username + random)>
------WebKitFormBoundary...
Content-Disposition: form-data; name="userPwd"

<RSA(password + random)>
------WebKitFormBoundary...
Content-Disposition: form-data; name="userPIN"

<RSA(code + random)>
------WebKitFormBoundary...
Content-Disposition: form-data; name="userLoginMode"

1
------WebKitFormBoundary...--
```

响应：

```json
{"code":"999999","info":"账号或密码错误!","data":null}
```

关键：

- **不是 JSON**；用 JSON 会得到“解密失败”或错误；
- body 944 字节；字段均为 RSA 密文；
- 原样重放成功；篡改 `userName` 密文 → “账号/密码解密失败”；
- 从零生成（公钥+随机数+multipart）→ “账号或密码错误”；
- 说明协议已复现，失败是账号问题，不是算法/格式。

---

## 2. 协议适配器

### 2.1 模型

```json
{
  "id": "proto_...",
  "name": "61.210-login-multipart-rsa",
  "request": {
    "method": "POST",
    "url": "/login/login",
    "content_type": "multipart/form-data",
    "fields": [
      {"name": "userName", "source": "crypto", "adapter": "rsa", "template": "{{username}}{{random}}"},
      {"name": "userPwd", "source": "crypto", "adapter": "rsa", "template": "{{password}}{{random}}"},
      {"name": "userPIN", "source": "crypto", "adapter": "rsa", "template": "{{pin_or_random}}"},
      {"name": "userLoginMode", "source": "static", "value": "1"}
    ]
  },
  "crypto": {
    "type": "rsa",
    "padding": "pkcs1v15",
    "key_source": {"method": "GET", "url": "/login/getPublicKey", "path": "body", "encoding": "base64"},
    "random_source": {"method": "GET", "url": "/login/getRandomNumber", "path": "body"}
  },
  "response": {
    "success": {"json": {"code": "0"}},
    "failure": {
      "invalid_credentials": ["账号或密码错误"],
      "decrypt_failed": ["解密失败"],
      "locked": ["次数超过最大值", "锁定", "稍后再试"]
    }
  }
}
```

### 2.2 支持的 Content-Type

| 类型 | 解析 | 编辑 | 生成 |
| --- | --- | --- | --- |
| `application/json` | JSON | 树/文本 | 是 |
| `application/x-www-form-urlencoded` | 键值 | 表单 | 是 |
| `multipart/form-data` | 字段/文件/边界 | 字段/文件 | 是 |
| `application/xml` | 文本 | 文本 | 是 |
| `text/plain` | 文本 | 文本 | 是 |
| 二进制 | 哈希/下载 | 不可编辑 | 原样 |

规则：

- 自动识别 Content-Type；不存在时按 body 特征推断；
- multipart 必须保留/重建 boundary；
- 不把 multipart 当 JSON；错误提示“格式不匹配”，不要误报“加密失败”；
- 文件字段走 artifact，不内联大文件；
- 发送前重算 Content-Length。

### 2.3 字段来源

| 来源 | 说明 |
| --- | --- |
| `static` | 固定值（userLoginMode=1） |
| `input` | 用户输入（用户名/密码） |
| `secret` | 加密存储的凭据 |
| `crypto` | 加密后的值 |
| `extract` | 从响应/页面提取（token/random） |
| `file` | 上传文件 |

---

## 3. RSA/随机数流程

### 3.1 61.210 算法

```text
1 GET /login/getPublicKey → base64 DER 公钥
2 GET /login/getRandomNumber → random
3 RSA_PKCS1v15(username + random) → userName
4 RSA_PKCS1v15(password + random) → userPwd
5 RSA_PKCS1v15(code + random) → userPIN
   - code 为空时，加密 random 本身
6 multipart POST /login/login
   userName/userPwd/userPIN + userLoginMode=1
```

实现：

- 服务端用 Go `crypto/rsa` + `x509.ParsePKIXPublicKey`；
- 支持 PKCS#1 v1.5 与 OAEP；
- 公钥编码 base64/DER/PEM 自动识别；
- 随机数来源可配置（响应 JSON/文本/页面）；
- 加密结果 base64；
- 字符编码 UTF-8；注意 `+`/`/`/`=` 在表单/multipart 中不额外转义（multipart 原样）。

### 3.2 验证

- 篡改 `userName` 一个 base64 字符 → 期望“解密失败”；
- 从零生成 → 期望“账号或密码错误”；
- 两者都成功，说明协议复现正确；
- 若返回“解密失败”，优先检查：
  1 Content-Type 是否 multipart；
  2 公钥/随机数是否最新；
  3 拼接顺序/编码；
  4 字段名/大小写；
  5 boundary/Content-Length。

### 3.3 其他加密

| 类型 | 支持 | 说明 |
| --- | --- | --- |
| RSA PKCS#1 v1.5 | P0 | JSEncrypt 风格 |
| RSA-OAEP | P1 | SHA-1/256 |
| SM2 | P1 | 国密 |
| AES | P1 | key/iv 来源 |
| 自定义 JS | P1 | Browser Worker 调用页面函数 |

---

## 4. 从抓包到宏

### 4.1 抓包

- 浏览器 Worker/Playwright 捕获登录请求；
- 记录：URL/method/headers/content-type/body/boundary/response；
- 脱敏 Cookie/Token/密文；
- 生成 `http_exchange`；
- 识别 multipart 字段/文件；
- 识别加密：字段长度/base64/JS 库/公钥端点。

### 4.2 自动生成宏

```text
捕获请求
  → 解析字段
  → 识别 static/input/crypto
  → 识别公钥/随机数前置
  → 生成 flow（GET key → GET random → crypto → POST → verify）
  → 人工确认字段映射
  → 测试连接
```

要求：

- 不把密文写死到宏；
- 用户只需填用户名/密码/PIN；
- 随机数/公钥每次登录重新取；
- 失败给具体步骤/字段。

### 4.3 从零生成

输入：公钥 URL、随机数 URL、字段映射、Content-Type；
输出：可直接发送的 multipart 请求；
用于：

- 抓包不可用（无浏览器/HTTPS pinning）；
- 复现/验证；
- 批量登录（受锁定保护）。

---

## 5. 重放与篡改

| 操作 | 说明 | 预期 |
| --- | --- | --- |
| 原样重放 | 同 cookie/body/boundary | 同响应 |
| 改字段 | 改 `userName` 密文 | 解密失败/账号错误 |
| 改明文 | 用新账号重新加密 | 账号错误/成功 |
| 改 Content-Type | multipart→JSON | 解密失败/400 |
| 删字段 | 缺 `userPIN` | 400/错误 |
| 改 boundary | 不匹配 | 解析失败 |
| 改 `userLoginMode` | 1→2 | 行为差异（需授权） |

规则：

- 重放保留原始 exchange，生成新 exchange；
- 篡改只读验证，不修改目标状态；
- 失败分类：格式/解密/账号/锁定/验证码；
- 不把“解密失败”误报为“弱口令”。

---

## 6. 证据

每次协议验证保存：

```json
{
  "protocol_id": "proto_...",
  "request": {"exchange_id":"exc_...", "content_type":"multipart/form-data", "body_sha256":"..."},
  "response": {"status":200, "code":"999999", "message":"账号或密码错误"},
  "variant": "original|replay|tamper_userName|from_scratch",
  "crypto": {"type":"rsa", "padding":"pkcs1v15", "key_sha256":"..."},
  "result": "protocol_confirmed|decrypt_failed|format_error",
  "operator": "alice",
  "time": "..."
}
```

- 密文/ Cookie 脱敏；
- 公钥只存哈希/指纹；
- 随机数不存明文（或只存哈希）；
- 证据进入 Chain Manifest（`05`）。

---

## 7. 61.210 验收

| 项 | 期望 |
| --- | --- |
| 抓包 | 捕获 multipart `/login/login` |
| 原样重放 | 返回“账号或密码错误” |
| 篡改 userName | 返回“解密失败” |
| 从零生成 | 返回“账号或密码错误” |
| Content-Type | 明确显示 multipart + boundary |
| 字段 | userName/userPwd/userPIN/userLoginMode |
| 加密 | RSA + 公钥 + 随机数 |
| 证据 | 请求/响应/哈希/时间/操作人 |
| 错误分类 | 格式/解密/账号/锁定分开 |

---

## 8. 验收清单

- [ ] multipart 可解析/编辑/生成；
- [ ] JSON/form/multipart 不混淆；
- [ ] RSA PKCS1/OAEP 可选；
- [ ] 公钥/随机数自动获取；
- [ ] 抓包→宏→测试连接可用；
- [ ] 从零生成可用；
- [ ] 原样/篡改/重放证据落库；
- [ ] 失败分类准确；
- [ ] 脱敏/审计/范围可用。
