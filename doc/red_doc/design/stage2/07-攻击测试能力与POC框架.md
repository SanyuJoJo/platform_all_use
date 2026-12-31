# 07 攻击测试能力与 POC 框架

> 目标：在“能进得去、能改包”之后，补齐真正能打穿 61.210 这类网关的测试能力：越权、文件、命令、SSRF、XXE、SQLi、XSS、CSRF、竞态/走私、JWT/SSO。
> 对应功能：TC-01~TC-26。所有能力默认只读、需授权、可停止；破坏性动作默认禁止。

---

## 1. 现状与差距

现有内置模板主要是：

- 安全头/Cookie/CORS/目录列表/敏感文件；
- TLS/基线/弱口令（可选）；
- Fuzz 的错误/反射/模板求值信号。

61.210 的高价值点在：

- 认证/会话/越权；
- 文件下载/上传/路径穿越；
- 命令注入/SSRF/XXE；
- 管理台 SQLi/XSS/CSRF；
- SSO/JWT/UKey。

因此需要从“配置检查器”扩展到“可验证的攻击测试能力”，但不能变成无护栏的爆破器。

---

## 2. 能力矩阵

| 域 | 能力 | 优先级 | 默认动作 | 证据 | 停止条件 |
| --- | --- | --- | --- | --- | --- |
| 认证 | 登录/验证码/SSO/JWT | P0/P1 | 单发/人工 | 请求/响应/截图 | 锁定/验证码/异常 |
| 授权 | 角色矩阵/IDOR/强制浏览 | P0 | 只读 GET | 角色对比/响应 | 403 激增/异常 |
| 文件 | 下载/上传/路径穿越 | P1 | 只读/ benign 文件 | 文件哈希/内容片段 | 检测到写入/异常 |
| 注入 | SQLi/XSS/SSTI | P1 | 只读验证 | 请求/响应/截图 | WAF/5xx 激增 |
| 服务端 | 命令注入/SSRF/XXE | P1 | OOB/只读证明 | 回连记录/响应 | 命中即停 |
| 客户端 | CSRF/点击劫持/CORS | P1 | 只读 POC | HTML 截图 | — |
| 协议 | 竞态/走私/Host 头 | P1 | 有限并发 | 响应差异 | 5xx/超时 |
| 基础设施 | 端口/服务/NSE/UDP/SSH | P1 | 只读探测 | Banner/版本 | 超时/限速 |
| POC | 声明式模板 | P2 | 审批后执行 | 请求/响应 | 失败/异常 |

---

## 3. 高价值能力明细

### 3.1 文件下载/路径穿越（TC-06/07）

适用：

- `/cert/download`、`/logAudit/downLoadFile`、`/inspection/report/download`；
- 参数为文件名/路径/ID。

测试：

1. 基线请求（正常文件）；
2. 替换为 `../`、编码、绝对路径、Windows/Unix 变体；
3. 对比状态/长度/内容特征（不得 dump 大量数据）；
4. 命中只保存必要片段 + 哈希 + 请求/响应；
5. 不下载敏感文件全文；不修改/删除。

证据：

- 原请求/替换请求；
- 响应头/长度/前 N 字节（脱敏）；
- 文件类型/路径推断。

### 3.2 文件上传（TC-06）

适用：

- license/证书/固件/配置上传。

规则：

- 必须审批；默认不执行；
- 只上传无害测试文件（文本/极小图片），不传 webshell/恶意固件；
- 验证类型/后缀/内容校验；命中即停；
- 上传后如产生文件，记录路径/哈希，尝试删除（若安全）；
- 不触发固件升级/重启。

### 3.3 命令注入（TC-08）

适用：

- `/netManage/toNetTool`（ping/traceroute/DNS/HTTP）；
- 配置/诊断接口。

方法：

- 时间盲（`sleep`）/OOB（DNS/HTTP 回连）；
- 不使用破坏性命令（`rm/reboot/shutdown`）；
- 命中只证明命令执行，不读取敏感文件/不横向；
- 回连域名使用平台专用、可审计的 callback；
- 命中即停，写高优先级发现。

### 3.4 SSRF（TC-09）

适用：

- URL 导入/代理/Relay/证书下载/远程配置。

方法：

- 平台 callback 域名（DNS/HTTP）；
- 只访问授权范围内/专用回连地址；不扫描内网；
- 禁止访问云元数据/本地文件（除非明确授权且只读证明）；
- 记录出网 IP/时间/请求；
- 命中即停。

### 3.5 XXE（TC-10）

适用：

- XML 证书/配置/license 解析。

方法：

- 外部实体/OOB；不读取大文件；
- 只证明解析器行为；
- 命中保存请求/响应/回连；
- 不上传恶意固件。

### 3.6 SQLi（TC-11）

适用：

- 搜索/过滤/排序/JSON 参数。

方法：

- 错误/布尔/时间/联合；只读；
- 不 dump 表/不写文件/不执行系统命令；
- 命中保存最小证明（版本/当前库/布尔差异）；
- WAF/5xx 激增即停。

### 3.7 XSS（TC-12）

- 反射/存储/DOM；
- 保存 payload、上下文、截图；
- 不批量打管理员/不投递钓鱼；
- CSP/编码分析；
- 存储型 XSS 需人工确认触发路径。

### 3.8 CSRF（TC-13）

- 检查 token/SameSite/Origin/Referer；
- 生成只读 POC 页面（不自动提交破坏性操作）；
- 对配置修改/重启类接口只证明“缺少防护”，不执行。

### 3.9 JWT/SSO（TC-01/02）

- JWT：none/alg 混淆/弱密钥/过期/kid 注入；
- SSO：redirect_uri/state/scope/断言签名；
- 只读验证，不伪造管理员会话用于破坏；
- 证据：token 解析、请求/响应、断言片段（脱敏）。

### 3.10 竞态/走私/Host 头（TC-14）

- 竞态：有限并发（默认 5），仅只读/可回滚操作；
- 走私：TE/CL 冲突，观察差异，不攻击生产代理；
- Host 头：找回密码/SSO/缓存，观察回连/跳转；
- 命中即停，避免影响业务。

### 3.11 用户枚举/注册/找回/MFA（TC-03/04）

- 用户枚举：登录/注册/找回密码的错误文案、状态码、时序差异；只做少量样本，默认 5 次，命中锁定即停。
- 注册：页面/接口是否可用；邀请码/组织选择；重复注册/账号接管；空壳注册页标注“无 API”。
- 找回密码：token 预测/重放/主机头注入/邮件链接；只验证流程，不真正重置他人账号。
- MFA：跳过/重放/备用码/信任设备；优先人工完成，不做自动绕过。
- 证据：请求/响应/时序/截图；结论默认 suspected，需人工确认。

### 3.12 基础设施/协议（TC-17）

- TCP/UDP/SYN/ICMP 探测；
- 服务版本/NSE（只读脚本）；
- SSH 算法/配置/用户枚举（不做爆破）；
- SNMP/NTP/DNS/HA/IPsec/SSL VPN 配置核查；
- 全端口需确认；速率限制。

---

## 4. POC 框架（P2）

### 4.1 目标

让用户导入/编写**声明式** POC，复用 Transport/范围/审批/证据，而不是在平台外跑脚本。

### 4.2 模板格式（YAML/JSON）

```yaml
id: example-cve-2026-0001
info:
  name: Example Gateway RCE
  severity: critical
  cwe: CWE-78
  references: ["https://..."]
  tags: ["gateway", "rce"]
variables:
  target: "{{BaseURL}}"
requests:
  - method: GET
    path: "/netManage/toNetTool?host=127.0.0.1;id"
    headers:
      User-Agent: "pentest-platform/poc"
    matchers:
      - type: word
        part: body
        words: ["uid=", "gid="]
    extractors:
      - type: regex
        name: output
        regex: "uid=.*"
stop:
  on_match: true
  max_requests: 1
safety:
  read_only: true
  destructive: false
  requires_approval: true
```

### 4.3 执行边界

- 只允许 HTTP/HTTPS（P2 再评估 TCP）；
- 变量白名单；禁止任意文件/命令/系统调用；
- 模板必须声明 `read_only/destructive/requires_approval`；
- 破坏性模板默认拒绝；只读模板也需范围/审批；
- 每次执行写 exchange/证据/审计；
- 失败/超时/异常停止；
- 模板版本/哈希固定，执行前校验。

### 4.4 POC 库

- 内置 POC 只读、低风险；
- 导入需签名/审核（P2）；
- 标签/适用产品/版本；
- 与指纹/CVE 映射；
- 不允许“一键全打”。

---

## 5. 与测试剧本/报告的关系

- 每个能力对应 WSTG/PTES 用例（见 `13`）；
- 用例状态：not_started/running/done/blocked；
- 命中 → 疑似/确认发现 → 报告；
- 未测/受阻 → 覆盖率/限制声明；
- POC 执行结果 → 证据/复盘包。

---

## 6. 数据模型

### 6.1 `pentest_test_module`

| 字段 | 说明 |
| --- | --- |
| `id/key/name/version` | |
| `category` | auth/access/file/injection/... |
| `wstg/ptes` | 映射 |
| `risk_level` | safe/low/medium/high |
| `read_only/destructive` | bool |
| `requires_approval` | bool |
| `config_schema_json` | 参数 |
| `builtin/enabled` | |

### 6.2 `pentest_test_run`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/operator_session_id/run_id` | |
| `module_key/version` | |
| `target/endpoint_id` | |
| `status` | queued/running/done/stopped/failed |
| `result` | hit/miss/inconclusive |
| `evidence_ids_json` | |
| `approval_id` | |
| `stop_reason` | |

### 6.3 `pentest_poc`

| 字段 | 说明 |
| --- | --- |
| `id/name/version/hash` | |
| `yaml/json` | 模板 |
| `severity/cwe/tags` | |
| `read_only/destructive` | |
| `status` | draft/approved/disabled |
| `created_by/approved_by` | |

### 6.4 `pentest_poc_run`

复用 `test_run`，`module_key=poc:<id>`；证据/审批/停止条件一致。

---

## 7. 接口

```http
GET  /api/v1/pentest/test-modules
POST /api/v1/pentest/test-modules/:key/run
GET  /api/v1/pentest/test-runs/:id
POST /api/v1/pentest/test-runs/:id/stop

GET  /api/v1/pentest/pocs
POST /api/v1/pentest/pocs
POST /api/v1/pentest/pocs/:id/validate
POST /api/v1/pentest/pocs/:id/approve
POST /api/v1/pentest/pocs/:id/run
```

运行请求必须带：

```json
{"project_id":"...","operator_session_id":"...","target":"...","approval_id":"...","dry_run":false}
```

---

## 8. 验收

- [ ] 对 `/cert/download` 能做路径穿越只读验证并留证；
- [ ] 对网络工具能做命令注入 OOB 证明（授权/审批）；
- [ ] 对 XML 解析点能做 XXE OOB（授权/审批）；
- [ ] 对搜索参数能做 SQLi 布尔/时间验证（只读）；
- [ ] 对反射参数能做 XSS 验证并截图；
- [ ] 对 JWT 能识别 none/弱密钥/过期；
- [ ] 破坏性动作默认拒绝；
- [ ] 所有命中可进入发现/报告/复盘；
- [ ] POC 模板不能执行任意系统命令/文件操作。

---

## 9. 明确不做

- 不提供自动提权/持久化/横向/免杀；
- 不默认爆破/喷洒；
- 不提供验证码破解；
- 不自动利用 RCE 获取 shell；
- 不攻击未授权目标；
- 不把 POC 变成“一键打全网”。
