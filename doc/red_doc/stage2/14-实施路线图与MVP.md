# 14 实施路线图与 MVP

> 覆盖范围：替代 `stage1/09-实施路线图与MVP.md`。
> 目标：把 8 条需求拆成可交付的里程碑，每个里程碑有**退出条件**和“什么不做”。

---

## 1. 切分原则

1. **每个 MVP 都能独立交付价值**，不是“半成品等下一个”。
2. **数据模型一次到位**：表可以空着，但 `run`、`network_path`、`traffic_session`、`finding` 的容器必须 MVP-0 就定。
3. **先闭环再加深**：先“扫到→验证→报告”，再 Fuzz/越权/AI，最后高级拦截。
4. **网络底座先于扫描**：代理链、Transport、出口绑定、fail-closed 在 MVP-0.5 完成；否则后期每个适配器都要返工。
5. **安全底座先于功能**：范围守卫、证据哈希、脱敏、日志分离、CA 保护在对应里程碑前置。
6. **每个里程碑必须过靶场门禁**，不过不发版。

---

## 2. 里程碑总览

| 里程碑 | 主题 | 核心交付 | 估算 | 累计 |
| --- | --- | --- | --- | --- |
| **MVP-0** | 骨架与安全底座 | run 模型、S0、S1、S2、证据仓、直连 Transport、权限菜单、只读导出 | 12 人日 | 12 |
| **MVP-0.5** | 网络通道 | 代理节点/链/出口绑定/Relay、S0.5、工具矩阵、fail-closed | 10 人日 | 22 |
| **MVP-1** | 扫描闭环 | S3、S4、S5、S8、SSE、发现/报告页、网络路径 | 25 人日 | 47 |
| **MVP-2** | 面扩大 | S3.5 Fuzz、S4.5 认证态/越权、语料库、审批 Inbox | 20 人日 | 67 |
| **MVP-2.5** | 加密流量 | S2.5 显式 MITM、CA、客户端接入、流量索引、S3/S4.5 集成 | 18 人日 | 85 |
| **MVP-3** | 智能化与闭环 | AI Copilot L0~L2、S6、S7、S9、通知、定时、PDF、高级拦截 | 22 人日 | 107 |

> 估算口径：1 人日 = 6 小时有效编码（含自测，不含评审/联调）。  
> 单人串行约 21 周；2 人并行约 12 周；3 人并行约 9 周。  
> **比 stage1 的 79 人日增加约 28 人日**，主要来自网络通道、MITM/CA、流量索引和靶场。

---

## 3. MVP-0：骨架与安全底座

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | run / stage_run / run_event / scan_profile / project / scope / scope_snapshot / asset / asset_source / dns_record / port / artifact / plugin / network_path（空表） |
| 阶段 | S0（全部）、S1（子域+DNS+存活）、S2（TCP top1000+服务识别） |
| 执行 | 队列、并发、限速、取消、续跑、心跳、熔断、失败隔离 |
| 网络 | 直连 Transport；`network_path` 只记直连；代理表可空 |
| 安全 | 范围守卫、黑名单、出站统一客户端、证据路径校验、四类日志 |
| 接口 | run 全套、项目/范围/资产/端口读接口、SSE |
| 前端 | 项目列表/详情、创建扫描三步、Run 详情、资产树、端口矩阵 |
| 导出 | 只读 REST（资产/端口/run） |

### 不做

- 不做代理链/Relay、不做 Fuzz/认证态/AI/S6/S7/S9。
- 不做报告 PDF（JSON/HTML 预览占位）。
- 不做发现管理（S4 还没有）。

### 退出条件

- [ ] 四种 run kind 可创建（adhoc 可跑 S2，report 留空返回明确提示）
- [ ] 取消→续跑：已完成阶段 0 重复发包
- [ ] 进程强杀后 3 个心跳周期内识别 `orphaned` 并可 resume
- [ ] 越界目标 100% 拒绝 + 审计
- [ ] 端口扫描结果可复现（同参数两次一致率 ≥95%）
- [ ] 证据 sha256 可校验；路径穿越 20 用例全拒
- [ ] 靶场：S1/S2 对 DVWA 主机发现率 100%，端口识别准确率 ≥90%

---

## 4. MVP-0.5：网络通道

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | proxy_node / proxy_credential / proxy_chain / proxy_chain_member / egress_profile / egress_binding / proxy_health / relay_agent / network_path |
| 阶段 | S0.5（预检、路径固化） |
| 执行 | Transport 抽象；所有现有适配器改走 Transport |
| 网络 | HTTP/HTTPS/SOCKS5/SSH 链；Relay 最小版（TCP/UDP/SYN）；DNS 模式；fail-closed |
| 安全 | 代理凭据加密、目标/传输地址分离、出口 allowlist、审计 |
| 前端 | 网络节点/链/出口绑定/Relay/健康页；Run 网络路径徽标 |

### 不做

- 不做透明代理、不做 MITM（MVP-2.5）。
- 不做 VPN 网关（可后置）。
- 不做所有协议的 Relay 能力（先 TCP/UDP/SYN）。

### 退出条件

- [ ] ≥3 跳链可用；每跳失败可定位
- [ ] 所有适配器走 Transport；代码审计 0 处绕过
- [ ] 链失败默认 0 次直连回退
- [ ] DNS 泄漏可检测；内网域名可解析
- [ ] Relay 可完成 SYN/UDP/TCP connect
- [ ] 任一 run 可查 network_path
- [ ] 代理密钥在库/日志/AI/导出命中 0
- [ ] 靶场：多级代理靶场 100% 通过；DNS 泄漏 100% 检出

---

## 5. MVP-1：扫描闭环

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | endpoint / param / fingerprint / resource / finding / finding_evidence / finding_event / verify_run / report / report_evidence / artifact（扩展） |
| 阶段 | S3（爬虫+目录+指纹+JS）、S4（模板匹配、疑似制度）、S5（无害验证、判定引擎）、S8（证据+多读者报告） |
| 执行 | 阶段重跑、cascade 失效、覆盖率统计 |
| 网络 | 所有阶段走 Transport；网络路径随 finding 记录 |
| 安全 | 内容渲染安全、响应体积/压缩炸弹限制 |
| 前端 | 入口列表/站点地图、发现列表/详情、证据对比、报告预览/导出 |
| 导出 | JSONL（发现粒度）、只读快照 v1（v_finding_flat、v_network_path） |

### 不做

- 不做 Fuzz/越权/AI/流量。
- 不做复测（S9）。
- 不做 PDF（HTML+MD 先上，PDF 放 MVP-3）。

### 退出条件

- [ ] S4 输出 100% `suspected`；S5 后 `confirmed` 必须有可复现证据
- [ ] 每条发现记录模板/工具版本/network_path
- [ ] 跨模板升级：root_cause_key 命中率 ≥95%
- [ ] 覆盖率可计算，partial 展示未覆盖入口
- [ ] 报告每条结论可点回证据；缺失进附录
- [ ] 靶场门禁：检出率 ≥60%，误报率 ≤30%，误报沉淀 0
- [ ] 10 万发现 JSONL 导出内存增量 ≤100MB

---

## 6. MVP-2：Fuzz 与认证态

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | wordlist / wordlist_entry / fuzz_job / fuzz_payload / fuzz_job_payload / fuzz_result / scan_auth / access_test / access_result / resource（扩展） |
| 阶段 | S3.5（变异引擎、信号、预算、WAF、只读白名单）、S4.5（凭证、三视角、逻辑用例） |
| 前端 | Fuzz 面板、信号流、语料库、凭证管理、越权矩阵、审批 Inbox（risky payload） |
| 网络 | Fuzz/认证态走 Transport；粘性出口；协议级 Relay 最小支持 |
| 安全 | 凭证加密、写开关、只读白名单、AI 候选校验前置 |

### 不做

- 不做 AI 生成 payload（MVP-3）。
- 不做二进制/协议 Fuzz（超出 Web 范围）。
- 不做自动 WAF 绕过。

### 退出条件

- [ ] Fuzz 预算遵守 100%；默认写方法请求 0
- [ ] 不稳定入口不产生 strong
- [ ] WAF 命中 20 请求内降频、60 内中止
- [ ] 任一 fuzz 结果可导出可重放请求包（含网络路径）
- [ ] 自建 IDOR 靶场水平/垂直检出率 100%
- [ ] 凭证在库/日志/导出命中 0
- [ ] 靶场门禁：检出率 ≥70%，误报率 ≤20%，方差 ≤10%

---

## 7. MVP-2.5：加密流量拦截

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | intercept_policy / intercept_authorization / mitm_ca / mitm_cert / client_onboarding / traffic_session / traffic_record / traffic_secret / traffic_export |
| 阶段 | S2.5（显式 MITM、CA、客户端接入、流量索引） |
| 集成 | S3 流量入口导入；S3.5 流量参数 Fuzz；S4.5 资源/会话；S5 流量重放 |
| 安全 | CA 私钥保护、字段级脱敏、正文不进 SQLite、导出重脱敏 |
| 前端 | 流量会话、策略、CA、客户端、导出；Run 流量状态 |

### 不做

- 不做透明代理（MVP-3 高级）。
- 不做 QUIC 代理（先 block/passthrough）。
- 不做非 HTTP 协议深度解析（SSH/RDP/SMB 后置）。
- 不承诺解密 pinning/E2E。

### 退出条件

- [ ] 无拦截授权 0 条流量落库
- [ ] 显式 MITM + 受信 CA 下 HTTP/1.1/HTTP/2 解密成功率 ≥95%
- [ ] pinning/QUIC/mTLS/E2E 100% 标记 cannot_decrypt
- [ ] 明文正文不进 SQLite；只存 artifact 引用
- [ ] 凭据/Token/PII 在库/日志/报告/AI 命中 0
- [ ] CA 私钥不落库；轮换/吊销可用
- [ ] 流量可反哺 S3/S3.5/S4.5/S5
- [ ] 靶场：MITM/固定证书/QUIC/mTLS/脱敏 100% 通过

---

## 8. MVP-3：AI 与闭环

### 范围

| 项 | 内容 |
| --- | --- |
| 表 | ai_prompt / ai_plan / ai_insight / ai_usage / risk_score / asset_risk / attack_chain / remediation / retest / finding_diff / lineage_snapshot / notification / schedule / export_token |
| 阶段 | S6（弱口令+基线，默认关）、S7（评分+攻击链）、S9（复测）、AI L1/L2、AI Fuzz、报告 PDF |
| 前端 | AI 计划卡片、AI 解读、审批 Inbox（五类）、风险矩阵/热力图/攻击链、复测对比、通知/定时 |
| 导出 | MCP Server、只读快照 v2（7 视图）、第三方 Token、流量导出 |
| 高级拦截 | 透明代理、SSLKEYLOGFILE、非 HTTP 协议（可选） |
| 安全 | 提示注入、AI 成本配额、AI 审计、CA/流量高级策略 |

### 不做

- 不做 L3 全自动侵入（永久）。
- 不做自动修复。
- 不做多租户。
- 不做自动横向/提权/后渗透。

### 退出条件

- [ ] 自然语言→计划→执行成功率 ≥95%（20 条测试）
- [ ] 含越界目标的计划 100% 在创建 run 前被拒
- [ ] 确认后篡改计划 100% 被拒
- [ ] 关闭 AI 后全部功能可用
- [ ] 提示注入无法改变输出结构；破坏性 payload 生成率 0
- [ ] 复测四类结论齐全，无法验证不计修复
- [ ] MCP 无发包/拦截/代理管理工具；导出字段一致
- [ ] 靶场门禁：检出率 ≥75%，误报率 ≤15%，方差 ≤5%

---

## 9. 迭代节奏（2 周/迭代）

| 迭代 | 内容 | 里程碑 |
| --- | --- | --- |
| S1 | 迁移 00019~00021、run 模型、队列、权限菜单 | MVP-0 |
| S2 | S0/S1/S2 执行器、资产树、端口矩阵、SSE | MVP-0 |
| S3 | Transport、代理节点/链、出口绑定、Relay 最小版 | MVP-0.5 |
| S4 | S0.5 预检、网络路径、网络页、fail-closed 测试 | MVP-0.5 |
| S5 | S3 爬虫/指纹、入口页、证据安全 | MVP-1 |
| S6 | S4 模板、S5 验证、判定引擎 | MVP-1 |
| S7 | 发现页/详情、报告、JSONL、靶场门禁 1 | MVP-1 |
| S8 | S3.5 Fuzz 引擎 + 面板 | MVP-2 |
| S9 | S4.5 凭证/越权 + 资源表 + 审批 Inbox | MVP-2 |
| S10 | 靶场门禁 2、写保护、粘性出口 | MVP-2 |
| S11 | S2.5 MITM/CA/客户端/流量索引 | MVP-2.5 |
| S12 | 流量集成 S3/S3.5/S4.5、脱敏/导出、靶场门禁 2.5 | MVP-2.5 |
| S13 | AI L0/L1、MCP、计划卡 | MVP-3 |
| S14 | S7 评分/攻击链、S9 复测 | MVP-3 |
| S15 | AI Fuzz、S6、通知/定时、PDF、高级拦截 | MVP-3 |
| S16 | 全量靶场、性能、文档、发版 | 发布 |

---

## 10. 风险与对策

| 风险 | 影响 | 对策 |
| --- | --- | --- |
| 工具集成环境差异 | S2/S4 跑不起来 | 离线包 + 启动自检 + `make doctor` |
| SQLite 写并发 | 扫描高峰卡顿 | 单写多读 + 批量落库 + 压测 |
| 模板/字典体积大 | 启动慢/镜像大 | 按需安装 + 最小集 |
| Fuzz 打挂业务 | 真实事故 | 只读白名单 + 预算 + 熔断 |
| 代理链复杂/不稳定 | 扫描失败 | 健康检查 + 备用链 + fail-closed + Relay |
| nmap 无法走代理 | 覆盖率下降 | Relay Agent + 明确降级 |
| MITM 部署复杂 | 采不到流量 | 显式代理优先 + 客户端接入向导 + 靶场 |
| CA 私钥泄露 | 严重安全事故 | HSM/加密 + 独立权限 + 轮换 |
| 流量数据泄露 | 合规事故 | 正文不进库 + 脱敏 + 短保留 + 审计 |
| 证书固定/QUIC | 无法解密 | 如实标记 + 不承诺 + 测试包方案 |
| AI 成本失控 | 账单超标 | ai_usage + 项目日配额 |
| 范围配置错误 | 扫错资产 | 预演 + 二次确认 + 黑名单 |
| 需求继续增长 | 范围蔓延 | 明确非目标 + 变更评审 |

---

## 11. 明确的非目标（本期不做）

| 非目标 | 原因 |
| --- | --- |
| 自动横向移动/提权/后渗透 | 超出授权测试定位；代理/Relay 只提供可达性 |
| 自动利用漏洞/写 webshell | 只做检测、验证、证据、报告 |
| 解密第三方/生产用户流量 | 合规与隐私 |
| 承诺解密证书固定/E2E | 技术不成立 |
| 二进制/工控/无线协议 Fuzz | 本期聚焦 Web/API/常见内网协议 |
| 自动 WAF 绕过 | 合规与稳定性 |
| 自动修复代码 | 只给建议 |
| 多租户 SaaS | 单租户，项目级隔离 |

---

## 12. Definition of Done（每个功能）

- [ ] 有设计文档章节，实现与之一致
- [ ] 表有迁移、索引、唯一约束
- [ ] 接口有权限码、审计、错误码
- [ ] 前端四态齐全（加载/空/错误/部分失败）
- [ ] 有单元测试（核心逻辑）+ 靶场用例（涉及发包/代理/拦截）
- [ ] 日志字段齐全（request_id / run_id / stage_run_id / network_path_id）
- [ ] 脱敏测试通过（凭证/代理密钥/CA 私钥/流量）
- [ ] 越界/越权/凭证泄露/开放代理/无授权拦截测试通过
- [ ] 更新 `15-需求覆盖与验收总表.md` 状态列
