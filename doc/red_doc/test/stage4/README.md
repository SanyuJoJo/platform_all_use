# 阶段 4 实测：渗透测试模块深度验收（以 61.210 攻防为例）

> 日期：2026-12-15 ~ 2026-12-16  
> 被测对象：`/code/platform_all_use`（backend-go + frontend，commit `6a5e946`，含 73 个迁移）  
> 靶机：`10.100.61.210`（NetSafe 安全互联网关；nginx 443 + OpenSSH_isecos 22）  
> 测试出口：本机 Windows 直连靶机（未走 SSH 到 61.210）；被测平台跑在 `192.168.56.14:8100`（`/opt/plats_tool/backend/bin/server` 同源二进制 + 共享 `app.db`，前端 Vite :3000 代理 /api→8000 做 UI 走查）  
> 范围声明：只做授权内只读验证；**未对 `admin` 做任何口令尝试**；未执行重启/关机/改配置；`admin` 口令为平台默认 `123456`（`auth/seed.go`），仅用于登录平台本身。  

---

## 0. 一页结论

| 维度 | 结论 | 评分（10 分制） |
|---|---|---|
| 功能完整性 | 项目/范围/快照、标准扫描、认证面/API 清单、工作台 Repeater、攻击链 12 态、手工发现/证据、项目报告、复测闭环均已落地并可调用 | 7.5 |
| 功能完备性 | 认证爬虫、登录宏（RSA/SM2/JSEncrypt）、Intruder、JWT、POC、IDOR、Cookie Jar、路径探测、SSRF 探测、指纹、导出/MCP 覆盖较全；但**写类/越权/上传/注入等真实攻击面覆盖浅** | 6.5 |
| 日常可用性 | 新人可跑通“扫描→看覆盖→改包→手工发现→报告”；但导航信息架构、若干契约/文案错误会误导读 | 6.5 |
| 61.210 攻防有效性 | 无凭据黑盒场景：**未攻破（目标加固较好）**；平台发现了 RSA-1024、注册空壳、登录无验证码、锁定弱、未认证 API 全 403 等真实结论（4 确认人工发现；3 条 JS 碎片误报已标记 false_positive；1 条旧“无验证码”待人工） | 7.0（对“能打穿”为 2.5） |
| 综合 | **可作为“配置核查 + 手工验证工作台 + 交付报告”使用；离“自动打穿登录型网关”仍有明显距离** | **7.0** |

**一句话**：相比 stage1（4.6）与 stage2（3.7），本轮平台已从“扫描器”升级为“带认证/改包/攻击链/报告的工作台”，日常 PT 的“看见→改包→留证→交付”链路可用；但真正攻破 61.210 这类系统，仍缺认证后自动覆盖、协议级登录成功判定、写类/越权/IDOR 深度验证，需要人工补位。

---

## 1. 文档索引

- 主报告：[`01-功能使用体验与完备性评估.md`](./01-功能使用体验与完备性评估.md)（使用流程、体验记录、完整性/完备性清单、不足与功能清单）
- 攻防实测：[`02-61.210渗透测试执行记录.md`](./02-61.210渗透测试执行记录.md)（目标画像、平台操作链路、发现与证据、为什么未攻破）
- 攻破路线与功能建议：[`03-攻破61.210可行路线与功能建议.md`](./03-攻破61.210可行路线与功能建议.md)（预认证还能测什么、拿到会话后的认证后攻击面、P0/P1/P2 功能清单；含新发现的 `X-Infosec-RemoteManager-ID` 畸形头 → 502 证据 `exc_74c4889d...`）
- 证据与截图：`assets/`（UI 截图 29 张；核心证据在正文引用）

| 资产 | 说明 |
|---|---|
| `ui-login.png` | 平台登录页（入口门禁） |
| `ui-overview.png` | 渗透测试总览：Quick Start、5 个方案卡片、待复核 4/高危 0 |
| `ui-menu-expanded.png` | 渗透测试 4 级菜单：总览/项目/Inbox/扫描/发现 + 测试能力/网络与流量/交付与自动化 |
| `ui-scans.png` | 发起扫描向导 |
| `ui-project.png`、`ui-project-mid.png` | 项目详情：下一步 10/11、风险分布、最近执行 |
| `ui-workbench.png`、`ui-workbench-list.png` | 请求工作台：History + Repeater |
| `ui-chains.png` | 攻击链编排列表 |
| `ui-finding.png` | 发现详情（人工/自动发现生命周期） |
| `ui-run.png` | 扫描详情：阶段、覆盖、事件 |
| `ui-inbox.png` | 待办 Inbox（70 条派生待办） |
| `ui-page-*.png`、`ui-final-*.png` | 13 个页面 UI 走查（projects/runs/findings/fuzz/access/risk/baseline/network/traffic/reports/ai/automation/export） |

---

## 2. 关键数据（本轮新增）

- 标准扫描（plan_key=standard）：`run_500656563abc4811bdd2f14e8147b3c4`、`run_1da4300831a749fcb792f677ff5bba7e` 均 `succeeded`，耗时 ~1.9~2.7s，16 次请求、8 阶段执行、2 跳过、覆盖**部分完成（score=1）**，0 确认发现。
- 认证面：14 条（login 9 / reset 3 / register 1 / init 1）；API 清单 13 条（全部 `auth_required=unknown`，JS 噪声 10/13）。
- 工作台：History 400+ 条；Repeater / Intruder / 复测 / 对比 / 复盘包可用。
- 登录宏：`rsa-jsencrypt` + `multipart/form-data` + `body.data` 提取流程**可对 61.210 复现登录请求**（返回“账号或密码错误”，证明协议与加密正确），但**失败时也无条件判成功**（见缺陷 B1）。
- 攻击链：`chn_826bd3650dcb4d24bcd52508855b7614` 12 态自动推进：`partial / no_session`；自动产出缺口“认证后状态未覆盖”，并生成链 manifest、链复测。
- 手工发现：新增 4 条（RSA-1024 low、注册空壳 info、未认证 403 info、锁定弱 info），均经人工复核置“确认”（confirmed）；证据链/复测可挂接（`ret_f7fbc815...`）。
- 说明：上述报告 `rpt_980e9e...` 生成于 12-16 01:30（手工发现复核前），所以正文是“确认 1 / 疑似 7”；复核后项目当前计数为 **confirmed 4 / false_positive 3 / needs_human 1**。报告可随时重新生成（但注意同标题会递增版本 v8/v9/v10，未覆盖旧版）。
- 项目报告：`rpt_980e9e4ecfc44dfe8e1f80829460c576`（`stage4 验收报告-含人工发现`，engagement，v10，HTML 11.6KB + PDF 631KB），正文含范围/方法/覆盖矩阵/确认发现/疑似附录/限制声明/签字栏。

## 3. 本轮发现的问题（按严重度，15 条）

见主报告 [`01-功能使用体验与完备性评估.md`](./01-功能使用体验与完备性评估.md) §3；摘要：
- **P0（3）**：登录宏失败判成功（`formLoginHeaders/legacyLogin` 仅判 HTTP 200，业务 `999999` 仍报成功）；认证爬虫 `include_js=true` 拉 693KB/5MB JS 导致连接 `RemoteDisconnected`（2 次复现）；报告页文案“项目级 Engagement 报告在 R2 接入”与已上线功能矛盾。
- **P1（7）**：HttpExchange 970KB 级响应把工作台/Run 页撑爆 + Repeater 30s 超时（前端 20s，报“请求已取消”误导）；搜索 `q` 参数经 `requests params` 被拒（手工 `?q=` 正常）→ 参数名/编码契约不一致；`/pentest/views` 要 `projectId` 而非 `project_id`；前端 `token_type` 下拉 JSON 选项缺枚举映射、`authFromSurface` 把页面 URL 当登录 API；Intruder 4 payload 因 2QPS `waitRate` 串行 2s+ 且前端 300s 超时；`/pentest/findings/batch` 要 `action` 而非 `status`/`finding_ids`；`/pentest/projects/:id/overview` 的 `project.can_write=false` 与 `/projects/:id` 的 true 矛盾。
- **P2（5）**：项目/报告计数与明细不一致（assets=3 entries vs 1 host；engagement 报告 `主机 0 · 条目 0`）；指纹弱（只有 nginx 无版本、无 NetSafe/CVE）；`preauth-surface` 的 tls=[]、ssh banner 为空（直连可看到 TLS1.3+OpenSSH_isecos）；`secret-findings` 把 app.js 普通字符串当 generic_secret 误报；报告 HTML 第 6 节列 17 个历史 run 噪声大、article 版本 v8/v9 重复堆积。

---

## 4. 61.210 攻防结论（不粉饰）

- 平台侧证据：仅 22/443；TLS 1.3 + 1.2（AES256/ECDHE）；证书 `CN=infosec, issuer rsa_root_3072, 2025-07-21~2035-06-29`；登录公钥 **RSA-1024**；登录 `POST /login/login` 为 multipart + RSA 密文；无验证码；第 1 次错误后第 2 次起返回“登录错误次数超过最大值”。
- 平台工具诚实结论：预认证面已测、未突破；认证后**未覆盖（无会话）**——报告明确写“未覆盖不等于无风险”。
- 人工直连补位：注册空壳（仅 `console.log`）、`/login/ssoLogin` 未配置 SSO、未认证 API 全 403、9 种绕过变体全 403、/dist/*.map 为 SPA fallback（非泄露）。
- 未对 `admin` 做口令尝试；对 `test` 的 2 次尝试可触发锁定，继续测试会造成 DoS，已停止。

---

## 5. 建议的下一步（产品）

1. **修 5 个 P0/P1 契约缺陷**（登录宏判定、crawl 大 JS 分块/流式读取、搜索参数、access token 枚举、文案/超时）。
2. **补“认证后”能力**：test 账号会话导入 / 登录宏成立判据 / AuthCrawl（带 AuthToken/Cookie）→ AuthzMatrix / IDOR / 写类只读证明。
3. **JS/API 提取降噪**：只保留 `/xxx/yyy` API 形态、URL 解码、去掉代码碎片；增加 HAR/OpenAPI 导入。
4. **护栏**：kill switch 持久化提示、Intruder 锁定保护、admin 账号默认排除、报告前后端文案一致。
5. **日常体验**：Inbox 去重（70 条里大量是历史遗留）；导航层级收拢；扫描结果 0 发现必须同屏显示“覆盖不完整 + 未覆盖原因”。
