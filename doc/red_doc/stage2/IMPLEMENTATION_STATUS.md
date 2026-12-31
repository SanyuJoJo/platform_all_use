# 渗透测试平台实现进度（代码侧）

> 依据：`doc/red_doc/stage2/`（权威基线）。
> 本次落地范围：**MVP-0** + **MVP-0.5** + **MVP-1** + **MVP-2** + **MVP-2.5 显式 MITM** + **MVP-3 S7/S9/AI/通知定时**。
> 更新：2026-12-02

---

## 1. 本次已实现

### 1.1 数据模型与迁移

| 项 | 位置 | 说明 |
| --- | --- | --- |
| 迁移 | `backend-go/migrations/00021_pentest_core.sql` | 项目/范围/快照/授权/run/stage_run/run_event/profile/egress/资产/DNS/端口/入口/网络路径/证据/插件/参数/指纹 |
| GORM 模型 | `backend-go/internal/models/pentest.go` | 与迁移字段对齐；开发环境 `EnsurePentestTables` 自动补表 |
| 表前缀 | `pentest_` | 全部按 stage2/02 命名；未出现 `scan_id` / `pentest_scan` |
| 唯一键 | 见迁移 | 资产 `(project_id, identity_key)`、端口 `(asset_id, port, protocol)`、入口 `(asset_id, url_hash, method)`、stage_run `(run_id, stage, attempt)`、事件 `(run_id, seq)` 等 |

> 说明：当前仓库 `00019/00020/00022/00023/00024` 为 License 相关迁移；渗透测试迁移使用 `00021`、`00041~00044`，避免版本号冲突。

### 1.2 统一执行模型（run）

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 四种 kind | ✅ | `scan / adhoc / retest / report` 统一入口 `POST /api/v1/pentest/runs` |
| 范围快照必填 | ✅ | 未指定时自动生成；adhoc 为 24h 一次性快照 |
| 出口必填 | ✅ | 创建项目时自动生成 `default-direct` 出口；未指定时使用项目默认 |
| 队列与并发 | ✅ | 优先级 0~9、每 2s 调度、全局 2 并发、单项目最多 2 个 |
| 取消 / 暂停 / 续跑 | ✅ | `canceled / paused / queued`；续跑会复用已完成阶段 |
| 心跳与 orphaned | ✅ | run/stage 每 10s 心跳；30s 无心跳标记 `orphaned` 并以 failed 允许 resume |
| 事件 / SSE | ✅ | `pentest_run_event` + `GET /runs/:id/stream`（游标 `since`） |
| 阶段幂等 | ✅ | `sha256(snapshot_hash|stage|params|upstream|egress|intercept)`；命中 succeeded 阶段时写 `reused` |

### 1.3 S0 / S0.5 / S1 / S2

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| S0 授权与范围 | ✅ | 不可变快照、include/exclude、硬黑名单（回环/链路本地/云元数据/组播/保留/平台保护） |
| S0.5 网络通道 | ✅（直连） | 校验出口、DNS 模式、fail-closed；代理链/Relay 在 MVP-0.5 接入，当前明确失败而非回退直连 |
| S1 资产发现 | ✅ | DNS A/AAAA/CNAME、域→IP 归并、存活探测、标题、URL 资产、入口、探针证据、网络路径 |
| S2 端口扫描 | ✅ | TCP connect（Top100 / Top1000 近似 / 深端口近似）、常见服务识别、HTTP banner、端口证据路径 |
| S3~S9 | ⏳ | profile 中默认关闭；如启用则写 `skipped` 并给出原因，不产生假数据 |

### 1.4 安全底座

- 所有阶段发包只通过 `Transport` 接口；MVP-0 只有 `DirectTransport`。
- 代理/Relay 出口模式当前 **fail-closed**，不会静默直连。
- 证据仓库：`<InstallRoot>/user_data/pentest/evidence/<run_id>/`，只写索引 + sha256；路径校验防穿越。
- 数据库不存正文：S1 探针只存响应头、标题、正文 sha256、大小。
- 审计：`run.create/cancel/pause/resume`、`scope.violation` 写入 `audit_log_operation`。
- Secret 字段未落地明文：MVP-0 尚未创建代理凭据/CA 私钥表，后续迁移按 `_enc/_ref` 约定。

### 1.5 接口

前缀：`/api/v1/pentest`

| 方法 | 路径 | 权限码 |
| --- | --- | --- |
| GET/POST | `/projects` | `pentest:project:view` / `pentest:project:manage` |
| GET | `/projects/:id` | `pentest:project:view` |
| GET/POST | `/projects/:id/scopes` | view / manage |
| POST | `/projects/:id/snapshot` | `pentest:project:manage` |
| GET | `/projects/:id/assets`、`/ports` | `pentest:project:view` |
| GET | `/assets/:id`、`/artifacts/:id` | `pentest:asset:view` |
| GET | `/profiles` | `pentest:scan:view` |
| POST | `/stages/:stage/preview` | `pentest:stage:adhoc` |
| GET/POST | `/runs` | view / `pentest:scan:run` |
| GET | `/runs/:id`、`/runs/:id/stream` | `pentest:scan:view` |
| GET | `/runs/:id/network-path` | `pentest:network:view` |
| GET | `/runs/:id/traffic` | `pentest:traffic:view` |
| POST | `/runs/:id/cancel`、`/pause` | `pentest:scan:cancel` |
| POST | `/runs/:id/resume` | `pentest:scan:run` |
| POST | `/runs/:id/stages/:stage/rerun` | `pentest:stage:rerun` |
| GET | `/read/...` | 只读路由组（项目/资产/run/网络路径） |

错误响应沿用平台统一格式；`404` 为资源不存在，`400` 为范围/参数校验失败。

### 1.6 前端

| 页面 | 位置 | 能力 |
| --- | --- | --- |
| 项目管理 | `frontend/src/views/pentest/projects/index.vue` | 项目列表/创建、范围增删、生成快照、资产/端口查看、创建扫描 |
| 扫描任务 | `frontend/src/views/pentest/runs/index.vue` | run 列表/筛选、自动刷新、阶段/网络路径/事件、取消/续跑、阶段重跑 |

菜单种子：`backend-go/internal/modules/menu/seed.go` →「渗透测试 / 项目管理 / 扫描任务」。
权限码种子：`backend-go/internal/modules/auth/seed.go`。
路由权限清单：`backend-go/internal/modules/route_perm/seed.go`。

### 1.7 单元测试

`backend-go/internal/pentest/pentest_test.go`：

- 黑名单/排除项/域名子域匹配；
- URL 规范化（大小写、默认端口、路径清理、query 排序）；
- 无范围拒绝创建 run；
- 创建 run 后快照/出口非空；
- adhoc 越界目标（169.254.169.254）拒绝；
- 取消后状态为 `canceled`。

`backend-go/internal/pentest/network_test.go`：

- 两级 HTTP CONNECT 代理链真实建连；
- 代理链 HTTP 请求；
- AES-GCM 凭据加密/解密；
- 代理节点/链/出口/授权 CRUD 与非直连出口未授权拒绝；
- `00041_pentest_network.sql` 实际执行。

---

## 2. 如何运行

```bash
# 开发环境（自动补表 + 种子）
cd backend-go
go run ./cmd/server

# 生产环境
make migrate-up   # 执行 migrations/00021_pentest_core.sql
```

### 2.1 构建验证（192.168.56.14）

```bash
# 后端
export PATH=$PATH:/usr/local/go/bin
cd /code/platform_all_use/backend-go
go test ./internal/pentest/... ./internal/modules/auth/... ./internal/modules/menu/... ./internal/modules/route_perm/...
go build -o /tmp/pentest_server ./cmd/server

# 前端（nvm 20）
source ~/.nvm/nvm.sh
nvm use 20
cd /code/platform_all_use/frontend
pnpm exec vue-tsc --noEmit
pnpm build
```

已通过：`go test`（pentest/auth/menu/route_perm）、Linux `go build`、`vue-tsc --noEmit`、`vite build`。

首次启动后：

1. 打开「渗透测试 → 项目管理」创建项目；
2. 添加 include 范围（域名 / CIDR / IP / URL 前缀），可加 exclude；
3. 生成快照；
4. 创建扫描（quick / standard / deep / web / network）；
5. 在「扫描任务」查看阶段、事件与网络路径。

---

## 2.2 MVP-0.5 网络通道（本次新增）

### 数据表

新增迁移 `backend-go/migrations/00041_pentest_network.sql`：

- `pentest_proxy_node`
- `pentest_proxy_credential`
- `pentest_proxy_chain`
- `pentest_proxy_chain_member`
- `pentest_egress_binding`
- `pentest_proxy_health`
- `pentest_relay_agent`
- 复用 `pentest_egress_profile` / `pentest_network_path`

### 后端能力

| 能力 | 状态 |
| --- | --- |
| HTTP / HTTPS CONNECT 代理 | ✅ |
| SOCKS5（无认证 / 用户名密码） | ✅ |
| 多级代理链（≥2 跳，最多 16 跳） | ✅ |
| 链失败 fail-closed，不回退直连 | ✅ |
| 每跳 TLS / SNI / 超时 / 基本认证 | ✅ |
| 代理凭据 AES-GCM 加密、只返回掩码 | ✅ |
| 节点/链测试 + 逐跳结果 | ✅ |
| 节点/链健康记录 | ✅ |
| 出口策略（direct/single_proxy/chain） | ✅ |
| 出口绑定（项目/目标/阶段/工具） | ✅ |
| 网络路径授权（非直连出口强制） | ✅ |
| Relay Agent 注册/心跳/吊销 | ✅（控制面） |
| Relay 任务通道（TCP/UDP/SYN） | ⏳ |
| SSH 隧道 / 反向隧道 / VPN | ⏳ |
| 透明代理 / MITM | ✅ |

### 执行器接入

- `Transport` 增加 `Describe()`，网络路径记录真实代理跳。
- S0.5 对代理链执行 `Probe`，逐跳健康写入 `pentest_proxy_health`。
- S1/S2 全部改为使用 run 级 Transport，不再直接使用全局直连。
- 通道失败返回阶段失败；不会静默直连。
- `network_path.path_json` 记录 mode/hops/fail_policy/dns_mode/dns_leak。
- `dns_mode=local` 且非直连时标记 `dns_leak=true`。

### 接口

前缀 `/api/v1/pentest/network`：

- `proxy-nodes` CRUD + `/test`
- `proxy-chains` CRUD + `/test`
- `egress-profiles` 列表/创建/停用
- `egress-bindings` 列表/创建/删除
- `authorizations` 列表/创建/撤销
- `health`
- `relay-agents` 列表/注册/心跳/吊销

新增权限：`pentest:network:manage`、`pentest:network:test`。

### 前端

新增页面 `frontend/src/views/pentest/network/index.vue`：

- 代理节点（新建/编辑/测试/吊销）
- 代理链（多跳编辑、成员查看、测试）
- 出口策略（direct / single_proxy / chain）
- 网络授权（非直连必需）
- 出口绑定
- 健康记录（DNS 泄漏标记）
- Relay 注册/吊销

创建扫描时新增「出口策略」选择。

### 测试

`internal/pentest/network_test.go`：

- 两级 HTTP CONNECT 代理链真实建连
- 代理链 HTTP 请求
- AES-GCM 凭据往返
- 00041 迁移 SQL 实际执行

---

## 2.3 MVP-1 扫描闭环（本次新增）

### 数据表

新增迁移 `backend-go/migrations/00042_pentest_finding.sql`：

- `pentest_finding`（唯一 `project_id + fingerprint`）
- `pentest_finding_evidence`
- `pentest_finding_event`
- `pentest_verify_run`
- `pentest_report`

### 阶段能力

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| S3 爬虫/指纹/入口 | ✅ | 同源 BFS、深度/页数/正文大小限制、URL 规范化、query 参数落库、技术栈指纹与证据、入口来源 crawl |
| S4 漏洞检测 | ✅ | 安全头、Cookie 属性、Server 版本泄露、目录列表、CORS、`.git/config`、`.env`、`.DS_Store`、Actuator/Swagger；**全部 suspected** |
| S5 无害验证 | ✅ | 复验头/Cookie/目录列表/CORS/暴露文件；confirmed / false_positive / needs_human；写 verify_run + evidence |
| S8 报告 | ✅ | HTML + JSON，确认发现正文 + 疑似附录；报告记录 + artifact |

### 制度与安全

- S4 只能写 `suspected`；S5 后才能写 `confirmed/false_positive/needs_human`。
- 人工复核写 `verdict_source=human`，误报必须写原因。
- 所有检测为只读 GET，不包含写入/利用/执行。
- 每个发现记录模板 ID/版本、插件版本、`origin_run_id`、网络路径 ID。
- `root_cause_key` 用于跨扫描关联；路径动态段归一为 `{id}`。
- 报告只把 `confirmed` 放进正文，`suspected/needs_human` 进附录。
- 锁：同一 `(project_id, fingerprint)` 去重，重复命中只 `seen_count++`。

### 接口与权限

新增：

- `GET /pentest/findings`、`GET /pentest/findings/:id`
- `POST /pentest/findings/:id/review`
- `GET /pentest/reports`、`GET /pentest/reports/:id`、`GET /pentest/reports/:id/download`
- 只读：`/pentest/read/findings/:id`

权限码：
- `pentest:finding:view`
- `pentest:finding:review`
- `pentest:report:view`

### 前端

- `frontend/src/views/pentest/findings/index.vue`
  - 状态/严重度/关键字筛选
  - 发现详情、证据、验证记录、事件
  - 人工复核 confirmed / false_positive / needs_human
- `frontend/src/views/pentest/reports/index.vue`
  - 报告列表、HTML 在线预览、下载
- 菜单新增「发现与证据」「报告」

### 内置 profile

`quick / standard / deep / web / network` 已启用 S3 → S4 → S5 → S8，并设置页数/入口数/验证数上限。

### 测试

`internal/pentest/finding_test.go`：

- 链接提取、技术栈指纹
- 动态路径归一
- 发现创建/去重/人工复核
- 模板复验（CSP、.env、.git/config）
- HTML 报告转义
- `00042` 迁移 SQL 实际执行

---

## 2.4 MVP-2 第一步：S3.5 Fuzz（本次新增）

### 数据表

新增 `backend-go/migrations/00043_pentest_fuzz.sql`：

- `pentest_wordlist` / `pentest_wordlist_entry`
- `pentest_fuzz_job`
- `pentest_fuzz_payload`
- `pentest_fuzz_job_payload`
- `pentest_fuzz_result`

### 引擎能力

| 能力 | 状态 |
| --- | --- |
| 只读 GET Fuzz | ✅ |
| 基线采样 3 次 + 稳定性判断 | ✅ |
| 变异类别：边界/分隔符/编码/反射/模板 | ✅ |
| risky payload 默认不执行 | ✅ |
| 每入口/每参数/每 run 预算 | ✅ |
| 限速与 WAF 熔断（连续命中 3 次中止目标） | ✅ |
| 信号分级 weak/strong | ✅ |
| strong 自动重放确认 | ✅ |
| 错误特征/反射/模板求值/状态/长度/相似度 | ✅ |
| strong → suspected finding | ✅ |
| 网络路径 + 请求/响应摘要 | ✅ |
| 内置安全语料库 | ✅ |
| AI Fuzz | ⏳ |

### 内置 profile

`standard / deep / web / network` 已启用 S3.5（light/deep），`quick` 默认关闭。

### 接口与权限

- `GET /pentest/fuzz/jobs`
- `GET /pentest/fuzz/results`
- `GET /pentest/fuzz/wordlists`
- 权限：`pentest:fuzz:view`

### 前端

`frontend/src/views/pentest/fuzz/index.vue`：

- Fuzz 任务列表与统计
- weak/strong 信号结果
- 内置语料库
- 创建 adhoc Fuzz Run

菜单新增「扩展测试」。

### 测试

`internal/pentest/fuzz_test.go`：

- 使用 fake Transport 完成一次真实 Fuzz job（无外网）
- SQL 错误特征触发 strong → suspected finding
- query 参数变异
- `00043` 迁移 SQL 实际执行

---

## 2.5 MVP-2 第二部分：S4.5 认证态与越权（本次新增）

### 数据表

新增 `backend-go/migrations/00044_pentest_access.sql`：

- `pentest_scan_auth`（凭证加密）
- `pentest_resource`（资源实例，唯一 `endpoint_id + resource_type + resource_id_norm`）
- `pentest_access_test`（唯一 `run_id + test_hash`）
- `pentest_access_result`
- `pentest_approval`（审批 Inbox，`00045_pentest_approval.sql`）

### 能力

| 能力 | 状态 |
| --- | --- |
| Cookie / Bearer / 自定义 Header 凭证 | ✅ |
| 凭据 AES-GCM 加密，只返回掩码 | ✅ |
| 三视角：anon / role_a / role_b / role_admin | ✅ |
| 未授权访问检测（anon 获取业务数据） | ✅ |
| 垂直越权检测（低权访问管理入口） | ✅ |
| 水平越权/IDOR（A 的会话 + B 的资源 ID） | ✅ |
| 资源 ID 从 query JSON 响应提取 | ✅ |
| 只读 GET，写操作默认禁止 | ✅ |
| 用例/结论/证据/网络路径落库 | ✅ |
| vulnerable → suspected finding | ✅ |
| 表单登录（声明式 GET/POST + Cookie/Token 提取） | ✅ |
| 业务逻辑数字参数边界用例（只读，needs_human） | ✅ |
| risky payload 审批 Inbox | ✅ |
| 脚本登录/复杂业务逻辑/写类测试 | ⏳ |

### 接口与权限

- `GET/POST /pentest/auths`、`DELETE /pentest/auths/:id`
- `GET /pentest/resources`
- `GET /pentest/access/tests`
- 权限：`pentest:auth:view/manage`、`pentest:access:view`

### 前端

`frontend/src/views/pentest/access/index.vue`：

- 凭证管理（新建/吊销，只显示掩码）
- 资源列表
- 越权用例与结论详情
- 一键创建 S4.5 adhoc Run

菜单新增「认证与越权」。

### 测试

`internal/pentest/access_test.go`：

- 凭证加密、JSON 不泄露 secret、Header 注入
- 未授权/垂直/水平判定
- 资源去重、query ID 替换、JSON 资源提取
- `00044` 迁移 SQL 实际执行

---

## 2.6 MVP-2.5：显式 MITM 流量拦截（本次新增）

### 数据表

新增 `backend-go/migrations/00046_pentest_traffic.sql`：

- `pentest_intercept_policy`
- `pentest_mitm_ca`
- `pentest_mitm_cert`
- `pentest_client_onboarding`
- `pentest_traffic_session`
- `pentest_traffic_record`
- `pentest_traffic_secret`
- `pentest_traffic_export`
- 复用 `pentest_intercept_authorization`

### 能力

| 能力 | 状态 |
| --- | --- |
| explicit_proxy 显式 MITM | ✅ |
| 根 CA 创建 / 吊销 / 证书下载 | ✅ |
| CA 私钥 AES-GCM 加密文件，DB 只存 key_ref | ✅ |
| 按 SNI/IP 动态签发叶证书 | ✅ |
| HTTPS CONNECT 解密（HTTP/1.1） | ✅ |
| SSLKEYLOGFILE（客户端 TLS） | ✅ |
| 上游 TLS keylog | ✅ MITM 运行期间直连/代理链/Relay 上游 TLS 密钥写入同一 keylog |
| WebSocket 升级透传（ws/wss） | ✅ 保存握手元数据与会话字节数 |
| WebSocket 帧级元数据 | ✅ 解析 opcode/长度/continuation，消息级记录方向、类型与大小，不落帧正文 |
| HTTP/2 MITM | ✅ ALPN 协商 h2，请求/响应元数据落库；上游优先 h2 |
| gRPC（HTTP/2） | ✅ 流式转发请求/响应，保留 `grpc-status` trailers；记录 method/URL/status/size 与消息数/payload 字节 |
| gRPC 正文证据 | ✅ 请求/响应 gRPC 帧写入 artifact；超过 `max_body_bytes` 标记截断；敏感模式自动标记 |
| gRPC protobuf 结构 | ✅ 统计顶层字段数/类型/字符串与二进制字节，不提取字段值 |
| protobuf descriptor 注册 | ✅ 项目级 `FileDescriptorSet` 上传/删除/缓存，`00057` 迁移 |
| gRPC 字段级解码 | ✅ 按 descriptor 动态解码为 JSON，敏感字段名自动替换 `***`，JSON 存 artifact |
| descriptor 管理 UI | ✅ 流量拦截页签：上传 FileDescriptorSet、查看 SHA256/上传人、删除 |
| gRPC 调用统计 | ✅ `GET /pentest/traffic/grpc-stats` 与前端页签：按方法聚合调用/错误/字节 |
| gRPC 趋势 / 错误 Top | ✅ 最近 24 小时按小时调用/错误，错误 Top10 方法 |
| 非白名单/passthrough CONNECT 直通，只记元数据 | ✅ |
| 策略 allowed_targets / break_inspect / passthrough | ✅ |
| 拦截授权 + CA 安装同意强制 | ✅ |
| 无授权不能启动代理 | ✅ |
| 客户端接入/验证 | ✅ |
| 流量会话/记录元数据 | ✅ |
| 正文只进 artifact，SQLite 只存引用 | ✅ |
| 请求/响应头脱敏 | ✅ |
| Set-Cookie/Token/密码索引为掩码 | ✅ |
| JSONL 元数据导出 | ✅ |
| SSLKEYLOGFILE（客户端 TLS） | ✅ 0600 文件，状态返回路径，`GET /intercept/proxy/keylog` 仅 manage |
| PCAP（客户端↔MITM 密文） | ✅ 每连接独立 `conn-*.pcap`，目录 `mitm-pcap/<policy>-<ts>/`，0600，256MB 轮转，按 retention_days 清理 |
| PCAP 文件管理 | ✅ 前端列表/按文件下载；`GET /intercept/proxy/pcaps` 与 `/pcaps/:name` |
| 透明代理（Linux） | ✅ SO_ORIGINAL_DST + SNI；uid/端口范围 iptables REDIRECT 已验证；脚本提供 enable/disable/status |
| eBPF / 内核抓包 | ⏳ |

### 流程

1. 创建 MITM CA；
2. 创建拦截策略（必须显式 allowed_targets 与 break_inspect）；
3. 创建拦截授权（必须 CA 安装同意 + 目标范围）；
4. 接入客户端并下载 CA；
5. 启动 explicit MITM 代理；
6. 客户端配置代理后访问目标；
7. 流量会话/记录落库，正文进证据仓库；
8. 按需导出 JSONL 元数据。

### 接口

- `/pentest/intercept/policies`
- `/pentest/intercept/authorizations`
- `/pentest/intercept/ca`
- `/pentest/intercept/clients`
- `/pentest/intercept/proxy/{start,stop,status}`
- `/pentest/traffic/sessions`
- `/pentest/traffic/records/:id/body`
- `/pentest/traffic/secrets`
- `/pentest/traffic/export`

新增权限：`pentest:intercept:view/manage/ca/client`、`pentest:traffic:body/export`。

### 前端

`frontend/src/views/pentest/traffic/index.vue`：

- 策略/授权/CA/客户端/会话
- 启动/停止 MITM 代理
- 会话详情、请求/响应正文查看
- 敏感信息（掩码）

### 测试

`internal/pentest/traffic_test.go`：

- 真实 HTTPS 目标 + 受信 CA 的显式 MITM 端到端解密
- WebSocket 升级透传：101 握手、双向 echo、`protocol=websocket` 会话/记录
- SSLKEYLOGFILE：TLS 握手后写入 `CLIENT_RANDOM` / `TRAFFIC_SECRET` 条目，文件权限 0600
- PCAP：校验全局 magic、包数量与合成 TCP 握手包
- PCAP/Keylog 保留：旧策略文件按 retention_days 删除，其他策略文件保留
- 生产验证：MITM HTTPS 请求生成 keylog（0600，4 条 secret），`GET /intercept/proxy/keylog` 返回 200 且内容一致
- PCAP：每条连接独立 `mitm-pcap/<policy>-<ts>/conn-*.pcap`（0600），含 SYN/SYN-ACK/ACK 与 TLS 密文包，可配合 keylog 由 Wireshark 解密
- PCAP 接口：`GET /intercept/proxy/pcap`（最新）、`GET /intercept/proxy/pcaps`（列表）、`GET /intercept/proxy/pcaps/:name`（指定文件）
- PCAP/Keylog 保留：启动代理时按 `retention_days` 清理同策略旧文件；前端可列出并逐个下载 PCAP
- 生产验证：`retention_days=7` 启动后，同策略 10 天前 keylog 与 pcap 目录被删除，其他策略文件保留
- 透明代理：Linux 通过 `SO_ORIGINAL_DST` 获取原目标，TLS 用 ClientHello SNI；启动需 iptables REDIRECT，平台不自动修改 iptables
- 透明代理启用：先创建 `mode=transparent` 策略并启动，再执行 `scripts/transparent-proxy-iptables.sh enable <port> 80,443 OUTPUT`；`disable` 回滚；`status` 查看
- 透明代理生产验证：直连透明端口 + HTTP Host 得到 `transparent-http-ok`，会话 `127.0.0.1:80 / http1 / decrypted`；TLS SNI 解析由单测覆盖
- 透明 TLS 端到端：临时 iptables 规则仅匹配 `uid=nobody + dport 8443`，`curl` 经透明代理访问 `https://127.0.0.1:8443/health` 返回 200；会话 `127.0.0.1:8443 / http2 / decrypted / TLS 1.3`；测试后规则已删除
- 生产验证：两次独立连接生成 2 个 `conn-*.pcap`（各 3782 字节），`GET /intercept/proxy/pcaps` 列表正确，按名称下载 200 且 magic 正确
- WebSocket 帧级元数据：text/binary/continuation 合并、方向/大小、close 事件
- HTTP/2 端到端：客户端 h2 → MITM 解密 → 上游 h2，记录 `protocol=http2`
- gRPC 一元调用：流式转发、`grpc-status` trailer 保留、`protocol=grpc` 记录、请求/响应帧数统计
- gRPC 正文 artifact + protobuf 顶层字段结构摘要（不存字段值）
- protobuf descriptor 上传校验 + 字段名解码 + 敏感字段 `***` 掩码测试
- gRPC 字段名解码：上传项目级 FileDescriptorSet 后，按方法动态解码为 JSON；敏感字段名值替换为 `***`，JSON 作为 artifact 保存
- 接口：`GET/POST /pentest/intercept/proto-descriptors`、`DELETE /pentest/intercept/proto-descriptors/:id`
- 前端「流量拦截 → gRPC Descriptor」支持上传 `.pb/.desc/.protoset`、查看与删除
- 前端「流量拦截 → gRPC 统计」展示调用总数、gRPC/HTTP 错误、请求/响应字节与按方法聚合明细
- gRPC 统计新增最近 24 小时按小时趋势与错误 Top10，前端以表格展示
- 会话/记录/正文 artifact/Set-Cookie 敏感信息落库
- 无拦截授权不能启动代理
- `00046` 迁移 SQL 实际执行

生产验证：

- 经 MITM 代理访问本地 WebSocket echo：`101 Switching Protocols`，帧回显 `echo:ping`
- 流量会话记录 `protocol=websocket`、`decrypt_status=decrypted`
- 帧级记录：`c2s text size=4`、`s2c text size=9`、`close` 事件，正文不落库
- HTTP/2：`curl --http2` 经 MITM 返回 `h2-ok proto=HTTP/2.0`，流量记录 `protocol=http2`、状态 200
- gRPC：经 MITM 调用 h2 gRPC echo，`grpc-status="0"`；记录 `protocol=grpc`、请求/响应各 1 帧/15B，protobuf 2 字段/11B 字符串，正文写入 artifact
- 上传 FileDescriptorSet 后，gRPC 请求/响应解码为 JSON：`{"text":"ping","password":"***"}`，JSON 作为 artifact 保存
- S8 报告新增 MITM 协议分布与 gRPC 调用明细（按项目汇总，含帧数与 payload 字节）
- S8 报告对前 10 条 gRPC 调用附带脱敏 JSON 预览与截断标记
- S8 报告新增 MITM 敏感信息索引（token/cookie 等，仅脱敏值）
- S7 将 MITM 敏感信息聚合为项目级确认发现，纳入风险评分与 S8 报告
- S7 将弱 TLS（1.0/1.1）与明文 HTTP 会话聚合为传输风险发现
- MITM 会话记录上游 `tls_version` / `alpn`，供风险模型与报告使用
- S7 参数支持 `weights`（critical/high/medium/low/info/confidence_bonus/asset_step）、`mitm_signals`、`mitm_signal_skip`
- S7 生产验证：`weights.high=5.0` + `mitm_signals=false`，high 发现评分变为 `53.0 / medium`，未新增 MITM 派生发现
- S7 生产验证：`mitm_plaintext_secret` 确认发现，风险分 `83.0 / high`
- S7 生产验证：`mitm_plaintext_http` 确认发现（1 个会话），风险分 `58.0 / medium`；弱 TLS 由单测覆盖
- S8 生产报告：4 条 gRPC 调用，请求/响应预览均为 `{"password":"***","text":"ping"}`

---

## 2.7 MVP-3：S7 风险评估 + S9 复测

新增 `backend-go/migrations/00047_pentest_risk_retest.sql`：

- `pentest_risk_score`
- `pentest_asset_risk`
- `pentest_attack_chain`
- `pentest_remediation`
- `pentest_retest`
- `pentest_finding_diff`

### S7
- 基于 confirmed finding 计算 0-100 风险分
- 资产级聚合（最高分 + 多问题加权）
- 同资产多问题生成攻击链
- 修复建议库沉淀

### S9
- `kind=retest` 必须绑定基线 run
- 按 `root_cause_key` / `fingerprint` 匹配
- 差异：`still_open / fixed / new / unverifiable`
- 无法确认修复时标记 `unverifiable`，不冒充 fixed

### 接口/前端
- `/pentest/risk/{scores,assets,attack-chains}`
- `/pentest/retests`、`/retests/:id/diff`
- 页面 `frontend/src/views/pentest/risk/index.vue`

---

## 2.8 MVP-3：AI Copilot L0/L1

新增 `backend-go/migrations/00048_pentest_ai.sql`：

- `pentest_ai_plan`
- `pentest_ai_insight`
- `pentest_ai_usage`
- `pentest_ai_prompt`

### 能力
| 能力 | 状态 |
| --- | --- |
| 自然语言 → 计划草案（规则引擎） | ✅ |
| 计划哈希校验，确认后创建 run | ✅ |
| 计划被篡改 100% 拒绝 | ✅ |
| AI 禁止直接发包/改发现状态 | ✅ |
| finding / run 规则解读 | ✅ |
| 用量表与配额表 | ✅ |
| 外部 LLM 接入 | ⏳ |
| AI Fuzz / 提示注入靶场 | ⏳ |

### 接口/前端
- `/pentest/ai/plans` + confirm/reject
- `/pentest/ai/analyze`
- `/pentest/ai/insights`、`/usage`
- 页面 `frontend/src/views/pentest/ai/index.vue`

---

## 2.9 MVP-3：通知与定时

新增 `backend-go/migrations/00049_pentest_notification.sql`：

- `pentest_schedule`
- `pentest_notification`
- `pentest_notification_event`

### 能力
- 定时任务按间隔创建 scan run
- 失败自动记录 `last_error` 并 5 分钟后重试
- run 结束写通知事件：`run.done` / `run.succeeded` / `run.failed` / `run.partial`
- 站内事件 + webhook
- webhook 最多重试 3 次，失败标记 `failed`
- 支持立即执行、测试通知

### 接口/前端
- `/pentest/schedules`（列表/创建/删除/立即执行）
- `/pentest/notifications`（列表/创建/删除/测试/事件）
- 页面 `frontend/src/views/pentest/automation/index.vue`

---

## 2.10 S6 弱口令与配置基线（本次新增）

新增迁移 `backend-go/migrations/00052_pentest_baseline.sql`：

- `pentest_baseline_standard`：基线标准版本（`baseline-v1`）
- `pentest_baseline_check`：逐检查项结果（pass/fail/skipped/error/info）
- `pentest_credential_hit`：弱口令命中（只存账号掩码、口令长度/强度）

### 能力

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 登录入口识别 | ✅ | 根路径与 login/signin/auth/admin 路径，识别 password 表单、action 与字段名 |
| TLS 协议基线 | ✅ | 协商版本、TLS 1.0/1.1 是否仍被接受 |
| TLS 证书基线 | ✅ | 过期、自签名、subject/issuer、有效期 |
| 安全响应头基线 | ✅ | CSP/XFO/XCTO/Referrer/HSTS，逐资产记录 |
| Cookie 基线 | ✅ | Secure / HttpOnly |
| Server 版本暴露 | ✅ | 记录并标记版本泄露 |
| HTTP 弱口令探测 | ✅（默认关闭） | 显式账号 + 内置极小字典；每账号最多 5 次；遇 429/423/锁定文本立即中止 |
| 协议级弱口令 | ✅（默认关闭） | SSH / FTP / Redis / MySQL / PostgreSQL / SMB / RDP，经 run Transport（可走 SOCKS5/HTTP 代理），仅测试 S2 已发现端口 |
| Redis 无认证 / FTP 匿名 | ✅ | 基线检查 + 高危 finding |
| SMB 签名 / RDP NLA | ✅ | SMB2 negotiate 检查 signing required；RDP X.224 检查 CredSSP/NLA |
| 凭据脱敏 | ✅ | 只存 `ad***`、口令长度、强度；不存明文 |
| 基线版本化 | ✅ | 每条结果带 standard_id/version |
| 网络路径 | ✅ | HTTP/TLS/登录/协议探测记录 network_path |
| S8 报告集成 | ✅ | 报告新增 S6 基线汇总、失败/跳过项与脱敏弱口令命中表 |
| SMB 弱口令 | ✅（默认关闭） | SMB2 NTLMv2 登录；命中只落脱敏信息；账号锁定/禁用/过期立即中止 |
| RDP 弱口令 | ✅（默认关闭） | 仅 CredSSP/NLA；服务端不提供 NLA 时标记 `skipped`，不误判为口令错误 |
| MySQL 完整认证 | ✅ | 支持 native / caching_sha2 快速认证；无 TLS 时走 RSA 公钥全量认证；服务端支持 SSL 时自动升级 TLS |

### 接口与前端

- `GET /pentest/baseline/checks`
- `GET /pentest/baseline/standards`
- `GET /pentest/baseline/credentials`
- 权限：`pentest:baseline:view`
- 页面：`frontend/src/views/pentest/baseline/index.vue`（检查结果、脱敏命中、创建 S6 adhoc run）
- 菜单：渗透测试 → 基线检查

### 安全边界

- S6 默认不执行弱口令；必须显式 `enable_weak_password=true` 且提供 `weak_password_users`。
- 口令字典固定为内置 6 条，不接受用户自定义口令列表，避免把自定义口令写入 `params_json`。
- 命中只写 `pentest_credential_hit` 与疑似 finding，不写原文到日志/报告/AI。
- 检测到锁定/限流信号立即停止并记录 `skipped`。

### 测试

`internal/pentest/baseline_test.go`：

- 登录表单 action/字段识别
- 弱口令命中只落脱敏信息，明文不落库
- 安全头缺失检查与基线版本落库

---

## 2.11 S8 PDF 报告（本次新增）

- 在 HTML/JSON 报告基础上，使用系统 `google-chrome --headless` 打印 PDF
- 自动使用系统 Noto CJK 字体，中文正常显示
- PDF 作为副产物保存，不阻塞 HTML/JSON 报告
- 报告表新增 `pdf_artifact_id` / `pdf_path`
- 下载接口：`GET /pentest/reports/:id/download?format=pdf`
- 前端报告页新增「下载 PDF」
- Chrome 不可用或打印失败时记录 `pdf_error`，HTML 报告仍然可用

验证：

- 远程 `go test` 覆盖真实 Chrome 生成 PDF 并通过 `%PDF` 校验
- 生产 API 实测：report run → PDF artifact → `download?format=pdf` 返回 `200`、约 232KB、文件头 `%PDF`

---

## 2.12 Relay 任务通道（TCP connect MVP）

新增迁移 `00054_pentest_relay_task.sql`：

- `pentest_relay_task`：任务队列（pending/running/done/error）

### 能力

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| Agent 任务拉取 | ✅ | Bearer Export Token + scope `relay_agent` |
| TCP connect 探测 | ✅ | Agent 内网执行，回传 open/latency/error |
| TCP banner | ✅ | 读取服务端首包 banner，回传摘要/长度/SHA256（不落完整正文） |
| TCP 端口扫描 | ✅ | 单主机端口列表（≤1024），64 并发，返回开放端口与延迟 |
| TLS 证书/协议 | ✅ | 内网 TLS 握手；返回版本/套件/ALPN/证书主体/签发者/到期/自签名 |
| 协议识别 | ✅ | SSH/FTP/SMTP banner、MySQL 握手版本/插件、Redis PING 认证状态、PostgreSQL SSL 支持 |
| SSH 协议级登录 | ✅ | 凭据 AES-GCM 加密存储，仅下发时解密；命中只落账号掩码/口令长度/强度 |
| PostgreSQL 协议级登录 | ✅ | Agent 通过 pgx 完成登录；命中只落脱敏信息 |
| Redis 协议级登录 | ✅ | AUTH/ACL 登录；命中只落脱敏信息 |
| MySQL 协议级登录 | ✅ | Agent 内 native/caching_sha2/sha256_password；支持 RSA 全量认证与 TLS 升级 |
| SMB 协议级登录 | ✅ | Agent 内 SMB2 + NTLMv2；仅验证凭据，不挂载共享 |
| RDP 协议级登录 | ✅ | Agent 内 CredSSP/NLA；非 NLA 目标返回明确错误，不猜测 |
| HTTP GET | ✅ | Agent 内网请求；URL 过范围校验；返回状态/关键头/正文长度/SHA256/预览 |
| UDP probe | ✅ | 回传 responded/latency/response_len；无响应不直接判死 |
| ICMP ping | ✅ | 优先 raw ICMP，失败回退 unprivileged ping socket |
| ICMP 主机发现 | ✅ | 支持 CIDR/主机列表，单次最多 256 地址，返回 alive_hosts |
| 任务授权 | ✅ | 创建任务时校验项目最新范围快照 |
| 跨项目隔离 | ✅ | Token 与 Agent 必须属于同一项目 |
| 幂等结果 | ✅ | 重复上报直接成功，不重复写入 |
| 任务 TTL | ✅ | 5 分钟未领取过期；列表/拉取时惰性清理为 expired |
| 任务取消 | ✅ | pending/running 可取消；列表与前端支持 canceled |
| 任务重试 | ✅ | done/error/canceled/expired 可复制为 pending；重试前重新校验项目范围 |
| 批量取消/重试 | ✅ | 单次最多 100 个；前端支持表格多选与批量操作 |
| 任务统计/容量 | ✅ | `/tasks/stats` 返回状态/类型统计；单 Agent 队列上限 100，满队列拒绝新任务 |
| 多 Agent 自动调度 | ✅ | `relay_agent_id=auto` 选择在线且 pending/running 最少的 Agent；前端默认自动选择 |
| S2 多 Agent 并发扫描 | ✅ | auto 最多选 4 个 Agent，按主机轮询分配任务并并发等待；统计返回 relay_agent_ids/tasks |
| S3 多 Agent 并发爬虫 | ✅ | auto 最多 4 个 Agent，种子轮询分配，最多 4 路并发等待；统计返回 relay_agent_ids |
| S1 多 Agent ICMP 分片 | ✅ | auto 最多 4 个 Agent，128 主机分片轮询分配并并发等待 |
| S1 HTTP 富化多 Agent | ✅ | 存活主机按 Agent 轮询分配，最多 4 路并发；DB 写入串行化 |
| S4 多 Agent 基础检测 | ✅ | 入口头/Cookie/目录/CORS 按 Agent 轮询分配并并发等待 |
| S4 多 Agent 敏感文件 | ✅ | 每个 origin 最多 8 条路径，任务按 Agent 轮询分配并并发等待 |
| Agent 能力匹配 | ✅ | auto 只选择声明支持任务类型的 Agent；未上报能力视为兼容；显式不匹配拒绝 |
| 调度策略 | ✅ | `relay_schedule=least_load/round_robin/capability`；S1/S2/S3/S4 均按策略解析 Agent |
| Agent 能力自动上报 | ✅ | Agent 每次 poll 上报支持的任务类型，平台自动更新能力声明供调度匹配 |
| S8 Relay Agent 汇总 | ✅ | 报告 JSON 新增 `relay_agents`，HTML 新增任务数/失败数/网络路径表 |
| S8 MITM 摘要 | ✅ | 协议分布、WebSocket 消息数、gRPC 调用明细（HTTP/gRPC 状态、帧数、payload）与脱敏 JSON 预览 |
| S8 MITM 敏感信息索引 | ✅ | 报告展示流量敏感信息类型/位置/掩码/置信度，仅脱敏值，不含明文 |
| MITM → S7 风险 | ✅ S7 将流量敏感信息转换为项目级确认发现（`mitm_plaintext_secret`），重复评估不重复创建 |
| MITM → S7 传输风险 | ✅ 弱 TLS（1.0/1.1）与明文 HTTP 会话生成 `mitm_weak_tls` / `mitm_plaintext_http` 发现 |
| S7 权重与开关 | ✅ `weights` 覆盖严重度/置信度/资产步进；`mitm_signals=false` 关闭派生；`mitm_signal_skip` 跳过指定信号；扫描表单可填 S7 参数 JSON |
| Agent 二进制 | ✅ | `backend-go/cmd/relay-agent`，部署为 `/opt/plats_tool/bin/relay-agent` |
| Relay TCP 隧道 | ✅ | HTTP Upgrade 长连接 + 多路复用帧；平台 `relayConn` 实现 `net.Conn`；Agent 侧建连目标 |
| chain_then_relay | ✅ | Agent 先经 HTTP CONNECT/SOCKS5 代理链，再连接目标；支持多跳与 Basic/用户名密码 |
| 隧道安全边界 | ✅ | 平台先做范围校验；并发流 ≤64；单流 128MB；空闲 10 分钟回收；半关闭/重置/超时 |
| 隧道连通性探测 | ✅ | `POST /relay-agents/:id/tunnel-probe`，按项目最新快照校验目标并读取一次 banner |
| 隧道 DNS | ✅ | Agent 侧解析 A/AAAA/CNAME，平台不再本地泄漏 DNS；网络路径 `dns_leak=false` |
| 隧道状态可视化 | ✅ | Relay 列表显示隧道连接状态；支持前端一键探测目标并展示 banner |
| Relay 出口自动选 Agent | ✅ | `relay_agent_id=auto` 按项目内已连接隧道的负载选择；网络路径记录实际 Agent |
| 隧道故障切换 | ✅ | auto 打开流失败时自动切换下一个在线 Agent，最多尝试 3 个 |
| 隧道运行指标 | ✅ | `/relay-tunnels` 与任务统计返回运行时长、活跃流、打开/失败次数、出入流量 |
| 隧道容量/限速 | ✅ 平台 `PENTEST_RELAY_MAX_STREAMS`/`PENTEST_RELAY_OPEN_RATE`，Agent `--max-streams`；超限返回明确错误并计数 |
| UDP/SYN/ICMP | ⏳ | 下一步扩展 |

### 接口

- `POST /api/v1/pentest/relay/agent/poll`（Agent 拉任务）
- `POST /api/v1/pentest/relay/agent/result`（Agent 回传结果）
- `GET /api/v1/pentest/relay/agent/tunnel`（Agent 隧道升级）
- `GET /api/v1/pentest/network/relay-agents/:id/tasks`
- `POST /api/v1/pentest/network/relay-agents/:id/tasks`
- `POST /api/v1/pentest/network/relay-agents/:id/tunnel-probe`（管理员连通性探测）

### 前端

网络通道 → Relay：

- 每个 Relay 新增「任务」入口
- 查看任务状态 / 结果 / 错误
- 创建 TCP connect 探测任务

### 实测

- 生产环境注册 Relay + 生成 `relay_agent` Token
- 创建 `192.168.56.14:8443` TCP 探测
- 运行 `relay-agent` 拉取并执行
- 任务结果：`done {"open":true,"latency_ms":11}`

---

## 2.13 S6 协议级登录补全：MySQL / SMB / RDP

### 共享协议实现

新增 `backend-go/internal/protoauth`，直连基线（S6）与 Relay Agent 共用同一套协议代码，避免两处实现漂移：

| 文件 | 内容 |
| --- | --- |
| `mysql.go` | MySQL 握手、native/caching_sha2/sha256_password、RSA-OAEP 全量认证、TLS 升级 |
| `ntlm.go` | NTLMSSP Type1/Type3、NTLMv2 响应、MIC |
| `smb.go` | SMB2 NEGOTIATE/SESSION_SETUP + SPNEGO，NTLMv2 登录 |
| `rdp.go` | X.224 协商、TLS、CredSSP/NLA（TSRequest） |
| `spnego.go` | DER/SPNEGO 编解码 |

所有连接通过调用方注入的 `DialFunc` 建立：基线走 `Transport.Dial`（可复用代理链），Relay Agent 走内网直连。实现只完成一次登录尝试，不读取业务数据、不挂载共享、不写目标。

### 能力补齐

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| MySQL Relay 登录 | ✅ | 新增 `mysql_auth` 任务；支持无 TLS 的 caching_sha2 RSA 全量认证 |
| SMB 弱口令 | ✅（默认关闭） | SMB2 + NTLMv2；支持 `DOMAIN\user`；锁定/禁用/过期立即中止 |
| RDP 弱口令 | ✅（默认关闭） | 仅 CredSSP/NLA；非 NLA 目标写 `skipped(nla_not_supported)` |
| 直连 S6 接入 | ✅ | `protocolLoginAttempt` 已分发 mysql/smb/rdp；SMB/RDP 不再只做配置检查 |
| Relay 结果脱敏 | ✅ | 命中只落 `username_mask`/`secret_length`/强度/网络路径；不落明文 |
| Relay 凭据加密 | ✅ | 新增三种 auth 任务同样使用 AES-GCM `secret_enc`，仅下发时解密 |
| S8 报告集成 Relay | ✅ | 报告新增 Relay 协议级登录命中（脱敏）、Relay 任务摘要、Relay 执行链路（阶段统计 + network_path） |
| Relay 导出/MCP | ✅ | Relay 任务 JSONL 导出；MCP 新增 `pentest_list_relay_tasks`，不返回凭据密文 |
| MITM/gRPC MCP | ✅ `pentest_list_relay_tunnels`、`pentest_grpc_stats`（可按方法过滤）、`pentest_list_mitm_sessions`、`pentest_list_mitm_secrets`（仅掩码） |

### 安全边界

- SMB/RDP 仍受 S6 总开关 `enable_protocol_weak_password` 控制，默认关闭。
- 口令字典仍为内置极小字典，不接受用户自定义口令列表。
- RDP 只做 NLA 凭据验证；服务端仅支持标准 RDP/TLS 时明确跳过，避免把“协议不支持”误报成“口令错误”。
- SMB 只验证会话建立，不进行 Tree Connect / 文件读写；账号禁用/锁定/过期视为中止信号。
- SMB `STATUS_SUCCESS` 若带 `IS_GUEST/IS_NULL` 会话标志，按失败处理，避免 Samba guest 回退造成弱口令误报。
- 所有命中只写 `pentest_credential_hit` 与疑似 finding，日志/报告/AI 不接触明文。

### 测试

`internal/protoauth/protoauth_test.go`（真实回环 socket，无需外网）：

- MySQL native / caching_sha2 快速认证 / caching_sha2 RSA 全量认证；
- NTLMv2 响应与 MIC 校验；
- SMB2 完整登录流程（成功 + 错误口令）；
- RDP X.224 + TLS + CredSSP/NLA（成功 + 非 NLA 跳过）；
- `SplitDomainUser` / MD4 / NTOWFv2 基础向量。

真实环境验证（`PROTOAUTH_LOCAL=1`，本机 Windows）：

- SMB：连接 `127.0.0.1:445`，错误账号/口令返回 `ok=false`，无协议错误；
- RDP：连接 `127.0.0.1:3389`，NLA 握手完成，错误账号/口令返回 `ok=false`；
- 顺带修复既有 `smbSigningCheck`：首包 `MessageId` 必须为 0，并移除未携带上下文的 3.1.1 方言，否则真实 Windows 会直接断开连接。

### 部署验证（192.168.56.14）

- 后端 `CGO_ENABLED=0` 静态构建，替换 `/opt/plats_tool/backend/bin/server`；
- Relay Agent 同步替换 `/opt/plats_tool/bin/relay-agent`；
- 前端 `pnpm build` 后替换 `/opt/plats_tool/frontend/deploy/main-app`；
- 旧二进制/前端已按时间戳备份；
- 重启后 `/health` 返回 `code=0 / status=ok / database=connected`，`https://127.0.0.1:8443` 正常，前端 `network-CFbwI0Es.js` 已包含新任务类型。

`internal/pentest`：

- `mysqlPasswordAttempt` 经 `Transport.Dial` 适配器完成登录；
- Relay 任务默认端口：MySQL 3306 / SMB 445 / RDP 3389；
- 三类凭据加密落库、不进入 `request_json`。

---

## 2.14 S2 Relay TCP 扫描

- 扫描方式新增 `relay_tcp`：S2 不再要求平台直连，可把 `tcp_scan` 任务下发给在线 Relay Agent。
- 每个目标主机下发一个 `tcp_scan` 任务，等待 Agent 回传开放端口后写入 `pentest_port`。
- 目标仍通过项目最新范围快照校验；未指定 `relay_agent_id` 或 Agent 离线时阶段明确失败。
- `network_path` 记录 `mode=relay` 与 `relay_agent_id`。
- 前端创建扫描时新增「Relay TCP 扫描（需在线 Agent）」及 Agent 选择。
- `scan_method=relay_tcp` / `relay_udp` / `relay_syn` 分别下发 `tcp_scan` / `udp_scan` / `syn_scan`；选择任一 Relay 扫描时会自动设置 `discovery_method=relay_icmp`。
- S1 支持 `discovery_method=relay_icmp`：通过 Relay Agent 做 ICMP 主机发现。
- S1 在 `relay_http=true` 时对存活主机追加 `http_fetch`：提取标题、Server、Content-Type 与同主机链接，创建 URL 资产与入口；链接必须通过范围校验。
- 选择 Relay 扫描方式时前端自动携带 `discovery_method=relay_icmp`、`relay_http=true` 与 `crawl_method=relay`。
- S3 支持 `crawl_method=relay`：通过 `crawl_site` 任务做轻量同主机 BFS，回传页面 URL/标题/同主机链接；平台写入 URL 资产与入口。完整正文/表单/技术指纹仍由直连 S3 负责。
- S4 支持 `check_method=relay`：通过 `http_fetch` 回传的安全头/Cookie/正文预览执行头缺失、Cookie 属性、Server 版本、目录列表、CORS 与敏感文件检查。
- S4 Relay 敏感文件探测每个 origin 最多 5 个、8 条路径；所有 URL 仍通过范围校验。
- `udp_scan` 回传 responded/closed 端口；S2 只把有响应的端口记为 open(udp)。
- `syn_scan` 使用 Agent 主机上的 nmap `-sS`（需 root/cap_net_raw + nmap）；返回开放端口。
- 前端扫描方式新增 Relay SYN；Agent 离线或 nmap 缺失时阶段明确失败。

---

## 2.15 Relay TCP 隧道（完整双向字节流）

- 新增 `backend-go/internal/relaytunnel`：HTTP Upgrade 长连接 + 多路复用二进制帧，不依赖 WebSocket 库。
- Agent 以 `--tunnel=true`（默认开启）建立并维护隧道；断线按指数退避重连。
- 平台侧 `relayTransport` 实现 `Transport`，`Dial` 返回 `net.Conn`，HTTP/TLS/协议客户端可无感复用。
- `egress.mode=relay` 时，run 的 Transport 自动切换到隧道；仍要求网络路径授权与范围校验。
- 安全边界：平台先校验目标范围；单隧道并发流 ≤64；单流 128MB；空闲流 10 分钟回收；半关闭/重置/超时传播；隧道每 30s 心跳。
- `POST /api/v1/pentest/network/relay-agents/:id/tunnel-probe` 供管理员验证连通性（读取一次 banner，不做任意转发）。
- DNS 通过隧道在 Agent 侧解析（A/AAAA/CNAME），`network_path.dns_leak=false`。
- nginx 8443 入口已支持 `Upgrade` 与 1 小时长连接超时，Agent 可通过 `https://<platform>:8443` 建立隧道。
- 前端 Relay 列表显示隧道状态，并提供目标探测对话框。
- `egress.mode=relay` 且 `relay_agent_id=auto`（或留空）时，按项目内已连接隧道的活跃流数量自动选择 Agent。
- `network_path` 记录实际使用的 `relay_agent_id` 与 `RelayAgentID` 列。
- auto 模式下打开隧道流失败（Agent 黑洞/目标不可达）会自动切换到下一个在线隧道，单次最多尝试 3 个 Agent；已建立流的字节流中断不做重放。
- 隧道运行指标：运行时长、活跃流、打开次数、打开失败次数、入/出流量；`GET /pentest/network/relay-tunnels` 与前端「隧道」页签展示。
- 隧道容量/限速：平台默认 64 流/Agent、200 次打开/秒，可用 `PENTEST_RELAY_MAX_STREAMS` / `PENTEST_RELAY_OPEN_RATE` 调整；Agent `--max-streams` 控制接受并发；超限计入 `rate_limited`。
- 生产验证：Agent `--max-streams 2` 启动成功，探测正常；`/relay-tunnels` 返回平台侧 `max_streams=64`、`opens_per_second=200`、`rate_limited=0`。
- `chain_then_relay` 出口：Agent 先经代理链（HTTP CONNECT / SOCKS5）再连接目标；链路凭据只经隧道传给 Agent，内存持有。
- 生产验证：`chain_then_relay` 经本地 CONNECT 代理扫描 `192.168.56.14:22`，代理日志出现 `CONNECT 192.168.56.14:22`，路径 `local → chain → relay_agent`。
- 已知限制：代理链凭据会下发到 Agent 内存；仅支持 TCP。

生产验证：

- 隧道探测 `192.168.56.14:22` 返回 `SSH-2.0-OpenSSH_8.2p1` banner。
- `egress.mode=relay` + `s2_port` 实测：3 个端口经隧道扫描，发现 `22/ssh`、`8443/https` 开放；`network_path.mode=relay`。
- `egress.mode=relay` + `s1_asset` 实测：DNS 在 Agent 侧完成，`network_path.dns_leak=false`。
- `egress.mode=relay` + `relay_agent_id=auto` 实测：两个在线隧道中自动选中一个，`network_path.relay_agent_id` 记录实际 Agent，扫描正常发现 `22/8443`。
- `GET /relay-agents` 返回 `tunnel_connected=true`；Agent 自动上报能力包含 `tcp_tunnel`。
- 越界目标 `10.255.255.1:22` 被范围校验拒绝。

---

## 2.16 stage4 M0（读得通）第一切片：稳定详情 + 可下钻 + SSE + 全局检索

> 实现时间：2026-12-09；范围：M0 的“读得通”核心，不含 M1 的评论/批量/Inbox，也不含 M2 的项目成员。
> 设计依据：`stage4/01`、`stage4/02`、`stage4/03`、`stage4/06`。

### 后端（`backend-go/internal/pentest/catalog.go`）

| 能力 | 接口 | 说明 |
| --- | --- | --- |
| 项目总览 | `GET /pentest/projects/:id/overview` | 资产/入口/端口/run/发现计数、严重度与复核状态分布、最近 10 次执行、高危资产 Top 8；仅用 SQLite/PostgreSQL 通用 SQL |
| 入口列表 | `GET /pentest/projects/:id/endpoints` | 按资产/类型/来源/方法/关键字过滤，offset 分页，按 `last_seen` 排序 |
| 入口详情 | `GET /pentest/endpoints/:id` | 入口 + 归属资产 + 参数 + 最近发现 + 计数 |
| 全局检索 v2 | `GET /pentest/search?q=&project_id=&types=&limit=` | 资产/入口/发现/run 分组检索；读 `pentest_search_doc`，SQLite FTS5（trigram）/ PostgreSQL pg_trgm，失败降级 LIKE；响应含 `search_mode`；按对象权限过滤 |
| 检索索引 | 写入方同步 + 启动探测 | 发现/资产/入口/run 写入时更新文档；软删除移除；启动时探测索引并补建 FTS，老库由数据迁移回填 |
| 资产详情扩展 | `GET /pentest/assets/:id` | 在原有来源/DNS/端口上增加入口、指纹、发现与计数 |
| 发现筛选扩展 | `GET /pentest/findings` | 新增 `asset_id`/`endpoint_id`/`source`/`confidence`/`sort`（severity/last_seen/first_seen/cvss） |

权限：只复用已有权限码（`pentest:project:view`、`pentest:asset:view`、`pentest:finding:view`、`pentest:scan:view`），未引入项目成员模型。
路由种子已同步到 `internal/modules/route_perm/seed.go`；菜单新增“总览”（`/pentest/overview`，`pentest:project:view`）。

### 前端

| 交付 | 文件 |
| --- | --- |
| 总览页 | `frontend/src/views/pentest/overview/index.vue` |
| 项目详情页（概览/范围/资产/入口/发现/执行） | `frontend/src/views/pentest/projects/detail.vue` |
| 发现详情页（七要素 + 证据查看器 + 验证 + 时间线 + 复核） | `frontend/src/views/pentest/findings/detail.vue` |
| 资产详情页（端口/入口/指纹/发现/来源/DNS） | `frontend/src/views/pentest/assets/detail.vue` |
| 入口详情页（参数/关联发现/原始参数） | `frontend/src/views/pentest/endpoints/detail.vue` |
| Run 详情页（阶段/失败目标/发现/网络路径/事件 + SSE） | `frontend/src/views/pentest/runs/detail.vue` |
| 设计系统组件 | `components/pentest/{PageHeader,EntityRef,StatusTag,SeverityTag,TimeText,JsonBlock,StateBlock}.vue` |
| 全局检索 | `components/pentest/GlobalSearch.vue`（`Ctrl+K`，按类型分组、键盘上下/Enter，显示 FTS5/pg_trgm/LIKE 模式） |
| 稳定路由 | `router/index.ts`：`/pentest/overview`、`/pentest/projects/:id`、`/pentest/findings/:id`、`/pentest/assets/:id`、`/pentest/endpoints/:id`、`/pentest/runs/:id`；`/pentest` 重定向到总览 |
| 菜单 IA | 13 个平铺项收敛为：总览/项目管理/扫描任务/发现与证据 + 测试能力 + 网络与流量 + 交付与自动化；旧库由 `reparentFromFlat` 一次性迁移，路径不变 |
| 列表改造 | 发现/扫描列表标题与“详情”改为稳定 URL，抽屉保留为“预览”；项目资产增加“打开”，新增“入口”页签 |
| 旧页面清理 | 风险/Fuzz/基线/AI：状态/严重度用组件，finding/asset/run/endpoint 用 `EntityRef`，`factors_json`/`plan_json`/`details_json`/`risks_json` 用 `JsonBlock` 查看 |

SSE：前端消费 `GET /pentest/runs/:id/stream?since=<seq>`，断线按 `since` 重连，失败降级 5 秒轮询并在页面标注“轮询更新”。
四态：新页面与新增面板均覆盖 loading/empty/error/ready；错误可重试。

### 验证

```text
cd backend-go
go build ./...                                   # 通过
go test ./internal/pentest/... -count=1          # 通过（含检索写入/FTS5/删除）
go test ./internal/migrate/... -count=1          # 通过（含老库检索回填）

cd frontend
npx vue-tsc --noEmit                             # 通过
pnpm build                                       # 通过
```

### 尚未完成（相对 stage4 M0/M1/M2）

- 搜索已切到 `pentest_search_doc` + SQLite FTS5 / PostgreSQL pg_trgm；SQLite 已实测 `mode=fts5`，PostgreSQL 集成环境尚未实测，10 万发现 P95 未压测。
- 风险/Fuzz/基线/AI 与核心详情页的 JSON/ID 已结构化；网络/流量/认证/导出/自动化仍未全部替换。
- 总览尚无 30/90 天风险趋势与覆盖缺口；可用性走查（5 人 × 8 任务）未执行。
- M1 未开始：`assignee/tags/comment`、批量分诊、Inbox、报告阅读器、复测差异。
- M2 未开始：网络拓扑、流量正文、越权矩阵、Fuzz/基线深度、项目成员。

---

## 2.17 stage4 M1：分诊、评论与待办 Inbox

> 实现时间：2026-12-09；详细记录见 `stage4/09-M1-落地记录.md`。
> 范围：负责人/标签/批量分诊/评论/Inbox；不含报告阅读器、复测差异、保存视图、撤销。

### 数据

- `pentest_finding` 新增 `assignee`、`tags_json`（迁移 `00059_pentest_collab.sql`）。
- 新增 `pentest_comment`（`entity_type/entity_id/author/body/mentions_json/deleted_at`）。

### 接口

- `PATCH /pentest/findings/:id`（`finding:review`）：状态/负责人/标签。
- `POST /pentest/findings/batch`（`finding:review`）：confirm/false_positive/needs_human/assign/add_tag/remove_tag，单次 ≤100，逐条结果。
- `POST /pentest/findings/batch/undo`（`finding:review`）：一次性撤销令牌，后端 10 秒过期，仅创建者可用。
- `GET /pentest/assignees`（`project:view`）：启用且有项目查看权限的用户。
- `GET/POST/DELETE /pentest/comments`：读 `finding:view`，写 `comment:write`。
- `GET /pentest/inbox`（`project:view`）：从发现/AI 计划/审批/失败 run/报告 5 类源表实时派生；内部按对象权限过滤。

### 校验

- 分诊状态仅 confirmed/false_positive/needs_human；误报必须写原因。
- 指派对象必须存在、启用、有 `pentest:project:view`；空串表示取消指派。
- 标签去空/去重/≤32 字/≤10 个。
- 评论作者由服务端取；本人/超管可删；拒绝 `<script>`/`<iframe>`，长度 ≤4000。
- 分诊/评论写 finding event 与审计；同步检索文档。
- 批量撤销快照仅内存、一次性、仅创建者、10 秒过期；恢复后重写事件与检索索引。

### 前端

- 发现列表：负责人/标签列与筛选；多选批量操作条（确认/误报/需人工/指派/加减标签）；成功后 5 秒倒计时撤销条。
- 发现详情：协作卡（负责人/标签保存）、评论区（列表/发表/本人删除）。
- 待办 Inbox：`/pentest/inbox`，5 类分组、项目筛选、直接处理（确认/误报/批准/拒绝/续跑/下载）。

### 验证

```text
go build ./...                                             # 通过
go test ./internal/pentest/... -count=1                    # 通过（含分诊/批量/评论/Inbox）
go test ./internal/migrate/... -count=1                    # 通过
go test ./internal/modules/{menu,route_perm,auth}/... -count=1  # 通过
npx vue-tsc --noEmit                                       # 通过
pnpm build                                                 # 通过
```

启动冒烟：`pentest_comment` 表与 `assignee/tags_json` 列存在；新路由未认证返回 401。

### 未完成

- 保存视图/分面/cursor；`pentest:finding:evidence` 拆分；评论 @ 送达；Inbox 已读/忽略。

---

## 2.18 stage4 M1：报告阅读器与复测差异页

> 实现时间：2026-12-09；详细记录见 `stage4/10-M1-报告与复测-落地记录.md`。

- 新增静态路由 `/pentest/reports/:id` 与 `/pentest/retests/:id`；报告/复测列表与 Inbox 均可直达。
- 报告阅读器：前端带 Token 取现有 `reports/:id/download` HTML；DOMParser 生成目录；移除脚本/iframe/内联事件与 `javascript:`；iframe sandbox 不执行脚本；支持打印/下载 HTML/PDF。
- 复测差异页：`GET /retests/:id` 增加 `findings` 摘要数组（批量，避免 N+1）；页面展示基线/复测 run、差异计数、逐条差异与发现引用、“无法验证不计修复率”。
- 本次无数据迁移；`GetRetest` 仅新增 `findings` 键，向后兼容。
- 验证：`go build ./...`、`go test ./internal/pentest/...`、`npx vue-tsc --noEmit`、`pnpm build` 均通过（前端 1m 59s）。

---

## 2.19 stage4 M1：保存视图

> 实现时间：2026-12-09；详细记录见 `stage4/11-M1-保存视图-落地记录.md`。

- 新增 `pentest_saved_view`（唯一键 project_id/owner/name），只存查询条件 JSON，不存结果/证据。
- 查询键白名单：project_id/status/severity/category/keyword/asset_id/endpoint_id/source/confidence/sort/assignee/tag；未知键与空值丢弃，JSON ≤4KB。
- 接口：`GET /pentest/views`（project:view）；`POST/PATCH/DELETE /pentest/views`（新增权限 `pentest:view:manage`）。
- 私有视图仅 owner 可见；`shared=true` 时同项目有查看权限者可见；更新/删除仅 owner 或超管。
- 前端发现列表：保存视图下拉、保存对话框（名称/共享）、应用后回填筛选与 URL、owner/超管可删除。
- 新增权限已同步 `auth_permission`、菜单“保存视图”按钮、`platform_route_permission`。
- 验证：`go build ./...`、`go test ./internal/pentest/...` 与 auth/menu/route_perm 测试、`npx vue-tsc --noEmit`、`pnpm build` 均通过（1m 11s）。

---

## 3. 已知边界（MVP-0 明确不做）

| 项 | 状态 |
| --- | --- |
| 代理节点/代理链/Relay/出口绑定 | ✅ 已实现（Relay TCP 隧道已接入） |
| S2.5 显式 MITM / CA / 客户端接入 / 流量索引 | ✅ 已实现（HTTP/1.1 + WebSocket + HTTP/2 + gRPC） |
| S3 爬虫/指纹、S4 内置检测、S5 无害验证、S8 HTML/JSON 报告 | ✅ 已实现（MVP-1） |
| S4.5 认证态/越权（cookie/bearer/header/form_login、三视角、IDOR、业务逻辑只读） | ✅ 已实现 |
| risky payload 审批 Inbox | ✅ 已实现 |
| 脚本登录、复杂业务逻辑、写类测试 | 后续里程碑 |
| AI Fuzz、WebSocket/gRPC Fuzz | 后续里程碑 |
| S6 弱口令、S7 评分/攻击链、S9 复测 | MVP-3 |
| PDF 报告、外部模板/nuclei 集成 | 后续里程碑 |
| 认证态爬虫、浏览器渲染爬虫 | 后续里程碑 |
| 透明代理 | ✅ 代码已支持，需外部 iptables 重定向 |
| Relay 任务通道（TCP/UDP/SYN） | 控制面已实现，任务通道未实现 |
| 全端口 | 当前用 1-1024 + 常见高位端口近似；接入 Relay/masscan 后再开真实全端口 |

---

## 4. 下一步建议

> 完整 backlog、优先级与验收标准见 `doc/red_doc/stage4/07-遗留功能与后续任务.md`。

1. **nuclei / 外部模板集成**：模板导入、变量渲染、匹配器、范围与限速。
2. **浏览器渲染爬虫 / 认证态爬虫**：Chrome headless、DOM/链接提取、子资源范围控制。
3. **全端口与 masscan**：真实 1-65535、速率预算、Relay 协同。
4. **eBPF / 内核抓包**：与现有用户态 PCAP/Keylog 并存。
5. **AI Fuzz / WebSocket / gRPC Fuzz**：AI 只生成建议，人工确认后执行。
6. **透明代理运维自动化**：iptables 规则生成、持久化、UID/端口白名单、回滚。
7. **stage4 M0~M2 可用性改造**：M0 第一切片已完成（见 2.16 与 `stage4/08-M0-落地记录.md`）；按 `stage4/01~06` 继续 M1/M2。
