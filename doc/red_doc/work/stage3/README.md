# Stage 3 改造进度（BlackBox-first）

> 依据：`doc/red_doc/design/stage3/` 与 `doc/red_doc/test/stage3/`
> 第一切片：C0 链骨架 + C1-1 multipart 协议 + 61.210 协议复现

---

## 1. 当前状态

| 切片 | 状态 | 说明 |
| --- | --- | --- |
| C0 链骨架/看板 | 完成 | chain/state/transition/gap/blocker/human、12 状态、BlackBox 看板 |
| C1 协议/凭据/预认证面 | 完成（MVP） | multipart 登录、RSA 协议复现、端口/TLS/SSH/RSA 摘要、端点枚举、fallback、绕过矩阵、凭据获取/无会话分支 |
| C2 预认证漏洞/报告 | 完成（MVP） | 链 Manifest、报告攻击链章节、文件/路径只读探测、fallback、密钥线索；预认证 SSRF/注入/命令仍走 stage2 SafeProbe |
| C3 Assisted/复测 | 完成 MVP（代码） | 链级复测、auto run、human tasks、switch-assisted、AuthCrawl/Matrix 执行器；61.210 无会话，目标级 Assisted 未验证 |

---

## 2. 本轮已实现

### 2.1 数据模型

- `pentest_chain`：攻击链容器（mode/branch/status/execution_mode/snapshot/egress）
- `pentest_chain_state`：12 状态 + attempt/幂等
- `pentest_chain_transition`：状态转移只追加
- `pentest_chain_gap`：覆盖缺口（no_session 不是 blocker）
- `pentest_chain_blocker`：硬停
- `pentest_human_task`：人工接管
- `pentest_preauth_surface`：预认证面摘要
- `pentest_chain_manifest`：链级 Manifest

迁移：`00071_pentest_stage3_attack_chain.sql`（PG 方言目录同步，版本 71）。

### 2.2 API

```text
GET/POST /pentest/chains
GET      /pentest/chains/:id
POST     /pentest/chains/:id/start
POST     /pentest/chains/:id/step
POST     /pentest/chains/:id/pause
POST     /pentest/chains/:id/resume
POST     /pentest/chains/:id/stop
POST     /pentest/chains/:id/switch-assisted
GET      /pentest/chains/:id/states
GET      /pentest/chains/:id/gaps
GET      /pentest/chains/:id/stats
GET      /pentest/chains/:id/timeline
GET      /pentest/chains/:id/manifest
POST     /pentest/chains/:id/preauth-surface
```

### 2.3 12 状态与无会话分支

```text
recon → auth_surface → protocol → credential_acquisition
                                      ├─ session → auth_crawl → authz_matrix → post_auth_vuln_probe
                                      └─ no_session → pre_auth_vuln_probe
→ evidence → report → retest → done/partial
```

规则已落地：

- `no_session` 写 gap，链状态 `partial`，不是 `blocked`；
- 认证后状态标记 `skipped` + reason `no_session`；
- `protocol` 无登录宏时 `partial`；
- `pre_auth_vuln_probe` 当前做预认证面摘要；
- `evidence` 自动生成 Chain Manifest；
- 链统计包含 states/coverage/gaps/next_actions。

### 2.4 前端

- 新页面 `/pentest/chains`
- 链列表 + 12 状态卡片 + 缺口 + 统计
- 启动/推进一步/自动跑到结束/暂停/停止/Manifest
- 总览新增“攻击链”入口

### 2.5 multipart 登录协议

- `content_type=multipart` 支持
- boundary 自动生成
- 字段按稳定顺序写入
- HTTP 请求按 multipart 发送
- 与 RSA/随机数/JSON 响应解析兼容

### 2.6 预认证面 / 端点 / 绕过 / 凭据

- `POST /projects/:id/preauth-surface/scan`
  - TCP/UDP 汇总、SSH banner、TLS 证书、登录 RSA 位数
  - 61.210：TCP 22/443、RSA 1024
- `POST /projects/:id/endpoint-enum`
  - 从 API 清单取 GET/HEAD，逐条只读请求
  - 记录状态/长度/Content-Type/body hash/fallback/verdict
  - 61.210：9 blocked、2 fallback、0 suspected
- `POST /projects/:id/bypass-matrices`
  - 路径/方法/头编码变形（GET/HEAD/OPTIONS）
  - 优先选择 403/401 端点作为 base
  - 61.210：9/9 blocked
- `POST /projects/:id/credential-acquisitions`
  - 记录 default 未审批、注册/找回/SSO 可用性
  - 61.210：`register_unavailable` → `no_session` → 继续预认证
  - 默认口令默认不执行，admin 排除
- 链看板按钮可分别触发这些动作

### 2.7 报告

- 报告 manifest 增加 `chain`（id/mode/status/branch/gaps）
- HTML 增加“攻击链”章节，明确“认证后未覆盖（无会话）”
- 复盘包与 chain manifest 独立

### 2.8 文件/路径/密钥

- `POST /projects/:id/path-probes`
  - `.env`/`.git`/穿越/备份/config 只读
  - 200 HTML 自动 fallback，403/400 blocked
  - 61.210：403 blocked / 200 fallback / config.js static
- `POST /projects/:id/secret-findings/scan`
  - 从 JS/config 提取私钥/云 key/通用 secret，只存掩码
  - 过滤示例/占位符，当前 61.210 0 条
- 结果进入 chain state / 报告

### 2.9 链级复测

- `POST /chains/:id/retests`
- 克隆链并重跑 12 状态
- 比较 baseline/retest branch
- verdict：`still_no_session` / `rechecked_with_session` / `rechecked`
- 61.210：`still_no_session`

### 2.10 C3 Assisted / 自动 / 人工接管

- `POST /chains/:id/run`：自动推进到 done/partial/needs_human，最多 14 步
- `POST /chains/:id/switch-assisted`：切换 Assisted 时同步 operator session 的 auth_profile/role
- 有会话时执行：
  - `session`：校验 active auth session
  - `auth_crawl`：复用 stage2 CrawlProject
  - `authz_matrix`：复用 stage2 RunRoleMatrix
  - `post_auth_vuln_probe`：标记需人工/审批，不默认执行破坏性
- 人工接管：
  - `GET/POST /chains/:id/human-tasks`
  - `POST /human-tasks/:id/claim`
  - `POST /human-tasks/:id/complete`
  - 链看板“人工接管”按钮

---

## 3. 目标级验收（61.210）

| 项 | 结果 |
| --- | --- |
| 真实登录 Content-Type | **multipart/form-data**（不是 JSON） |
| 平台重放 | 发到 `/login/login`，目标返回“账号或密码错误!” |
| 协议结论 | **已复现**；失败是账号问题，不再是“解密失败” |
| 有效会话 | 未获得（无测试账号）；记录 `no_session` |
| 认证后 | 未覆盖（符合 BlackBox-first） |
| 攻击链 | 61.210 链跑通 recon→preauth→evidence，状态 `partial`，gap `no_session` |
| 看板 | `/pentest/chains` 显示 12/12、缺口、分支、Manifest |

详细协议记录：`doc/red_doc/work/stage2/03-61.210目标级验收.md`。

---

## 4. 未完成（C2/C3）

- C2：文件/路径/信息泄露矩阵、预认证 SSRF/注入/命令（只读/OOB/审批）、报告逐项覆盖；
- C3：Assisted 会话/爬虫/角色矩阵/IDOR；链级复测；人工接管 UI；auto_safe/auto_full；
- 端口全量/UDP 协议确认、TLS/SSH 主动握手明细仍需扩展；
- 安全：审批/锁定/脱敏/审计在 stage2 基础上继续挂接；
- 复盘：按 `chain_id` 导入/重放/diff。

---

## 5. 部署/验收

- SQLite/PostgreSQL 迁移 73
- 后端 `go build` + `/opt/plats_tool/bin/restart.sh`
- 前端 `pnpm build` + 替换 `frontend/deploy/main-app`
- 健康检查 `http://127.0.0.1:8000/health` 200
- `go test ./internal/pentest/...`：通过
- `vue-tsc --noEmit`：通过
- 浏览器 `/pentest/chains`：预认证面/端点/绕过/凭据/文件路径/密钥/复测按钮可见，无 Console error、无横向溢出
- 61.210：路径探测 403 blocked / 200 fallback / config static；复测 `still_no_session`
- auto run：61.210 链自动到 `partial/no_session`
- 人工接管：create/claim/complete 实测通过
