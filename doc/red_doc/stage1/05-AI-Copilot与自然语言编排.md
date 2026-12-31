# 05 AI Copilot 与自然语言编排

> 覆盖范围：**裁决并替代** `red_doc/06` §1（AI 定位与边界）、§8（模型与调用策略）、§9（人机协同流程）。
> `red_doc/06` 其余章节（§3 四层上下文、§4 输出契约、§5 提示模板、§6 防幻觉、§7 防注入、§10 界面呈现、§11 结合点）继续有效。
> 本文解决 P0-2：需求 ⑤ 要求"用 AI 一键化扫描/分析/生成报告"，初版禁止 AI 触发扫描。

---

## 1. 冲突裁决

| 初版表述 | 问题 | stage1 裁决 |
| --- | --- | --- |
| "AI 不能触发扫描、不能修改范围、不能执行验证"（06 §1.2） | 直接否掉需求 ⑤ | **AI 不能直接发包，但能产出"可执行计划"，人工一键确认后由编排层执行** |
| "AI 只能写 insight" | 无法表达"我要扫这个" | 新增 `pentest_ai_plan`：AI 写计划表，人写确认 |
| "AI 是副驾驶" | 方向对，但缺操作层定义 | 明确 L0~L3 四级能力与硬闸 |

一句话：**AI 决定"想做什么"，人决定"能不能做"，编排层决定"怎么做"，执行层只负责"做"。**

---

## 2. 四级能力

| 级别 | 名称 | 能力 | 硬闸 | 默认 |
| --- | --- | --- | --- | --- |
| **L0** | 只读问答 | 查项目/资产/发现/趋势/证据元信息；解释结果 | 只读 API / MCP；无写权限 | 开 |
| **L1** | 计划提议 | 生成 scan plan / fuzz plan / report outline / 修复顺序 | 必须人工确认；计划必须过范围守卫与预算校验 | 开 |
| **L2** | 受限自动 | 在"被动~主动、无侵入"范围内自动执行计划 | 单项目开关；预算上限；只能选白名单阶段；全程审计；可一键取消 | 关（按项目开启） |
| **L3** | 全自动侵入 | 自动开启弱口令/写测试/危险 payload | **永久禁止** | 禁止 |

### 2.1 L2 的白名单阶段

只有这 6 个阶段允许 L2 自动执行：

`s1_asset`、`s2_port`、`s3_fp`、`s3_5_fuzz`（仅 safe/low payload）、`s4_vuln`（仅 safe 模板）、`s5_verify`（仅无害验证）

**永不允许自动执行**：`s6_cred`（可能锁账号）、`s4_5_access` 的写类用例、`s3_5_fuzz` 的 risky payload、任何 `write_methods=true` 的组合。

### 2.2 L2 的额外约束

- 单项目最多 1 个 L2 自动 run 在跑；
- L2 run 必须 `trigger_source=ai` 且 `ai_plan_id` 非空；
- 预估主机数超过 `max_scope_hosts`（默认 500）→ 强制降级为 L1（必须人工确认）；
- 连续 2 次 L2 run 失败 → 自动关闭该项目 L2 并通知管理员。

---

## 3. L0 只读问答

### 3.1 能力

| 用户问 | AI 做什么 |
| --- | --- |
| "上个季度 high 以上有哪些没修" | 调统计接口，返回带 ID 的列表 |
| "扫一下 example.com" | **不执行**，转 L1 生成计划草案 |
| "这条 SQL 注入是真的吗" | 拉取 `finding` + 证据摘要 + 验证记录，给"倾向 + 依据" |
| "为什么这条排第一" | 拉 `risk_score.factors_json`，解释因子 |
| "把报告导出给我" | 返回导出入口（需人点） |

### 3.2 实现形态

L0 走 **MCP Server**（见 `07`），不新增自定义协议。好处：Claude / OpenCode / 自研客户端都能接，且天然只读。

---

## 4. L1 计划（核心）

### 4.1 计划结构（`pentest_ai_plan.plan_json`）

```json
{
  "schema": 1,
  "intent": "扫一下 app.example.com 的 Web 面，重点看登录后越权和注入",
  "project_id": "prj_...",
  "profile": "standard",
  "targets": [
    { "kind": "domain", "value": "app.example.com", "note": "用户指定" },
    { "kind": "url_prefix", "value": "https://app.example.com/api/" }
  ],
  "stage_overrides": {
    "s3_5_fuzz": { "enabled": true, "params": { "profile": "light" } },
    "s4_5_access": { "enabled": true, "params": { "write_methods": false } }
  },
  "limits": { "qps_per_target": 5, "max_duration_s": 7200 },
  "risk_level": "active",
  "assumptions": [
    "用户未提供扫描凭证，S4.5 将跳过（需先在凭证管理页配置角色）",
    "已排除 prod-db.example.com（历史标记为生产核心）"
  ],
  "excluded": ["prod-db.example.com"],
  "estimated": { "hosts": 12, "endpoints": 340, "requests": 45000, "duration_s": 5400 },
  "warnings": [
    { "level": "warn", "message": "该网段包含数据库服务，建议只扫 443" }
  ],
  "requires_extra_confirm": false
}
```

### 4.2 计划校验（编排层执行，AI 无权跳过）

按顺序，任一失败即拒绝并返回结构化原因：

| # | 校验 | 失败处理 |
| --- | --- | --- |
| 1 | `project_id` 存在且用户有权限 | 拒绝 |
| 2 | 计划 JSON 通过 Schema | 拒绝（AI 重试 1 次后降级） |
| 3 | 每个目标都能被项目范围快照 `contains()` | 拒绝并列出越界项 |
| 4 | 目标未命中黑名单（元数据/回环/管理网段） | 拒绝，不可覆盖 |
| 5 | 阶段集合 ⊆ 允许集合 | 拒绝 |
| 6 | `limits` ≤ 系统上限 | 自动下调并提示 |
| 7 | 启用侵入性阶段（`s6_cred` / 写类）→ `risk_level=intrusive` | 强制 `requires_extra_confirm=true` |
| 8 | 预估主机数 > 阈值 | 强制 `requires_extra_confirm=true` |
| 9 | 计划未过期（默认 30 分钟） | 过期需重新生成 |
| 10 | 确认后 `plan_hash` 未变化 | 变化即拒（防前端篡改） |

### 4.3 确认流程

```
用户自然语言
   → AI 生成 plan（status=draft）
   → 校验（4.2）
   → 前端渲染"可执行卡片"：目标 / 阶段 / 限额 / 预估 / 风险 / 假设 / 警告
   → 用户点"确认并执行"（status=confirmed，写 confirmed_by/at/ip）
   → 创建 run(kind=scan, trigger_source=ai, ai_plan_id=...)
   → 执行
```

**任何字段修改都会改变 `plan_hash`**，用户改完必须重新确认——防止"确认的是 A，执行的是 B"。

### 4.4 计划过期

- `draft` / `awaiting_confirm` 超过 30 分钟 → `expired`，需重新生成（目标可能已变化）；
- 项目范围快照变更 → 未执行的计划全部 `expired`。

---

## 5. 端到端场景

### 5.1 场景一：一键扫描

```
用户："帮我扫一下 app.example.com，用标准强度，登录后的越权也要看"
AI  ：理解意图 → 生成 plan（profile=standard，开 S3.5，开 S4.5 只读）
      → 检查凭证：未配置 → 在 assumptions 里写明"S4.5 将跳过"
      → 预估：12 主机 / 4.5 万请求 / 90 分钟
前端：渲染计划卡片（含黄色警告"未配置凭证"）
用户：点"确认并执行"
系统：创建 run → 队列 → 执行 → SSE 实时进度
AI  ：每阶段结束自动出 L1 解读（跳转见 red_doc/06 §2）
```

### 5.2 场景二：AI 驱动的 Fuzz

```
用户："对刚才那个 search 参数做定向 fuzz，别太猛"
AI  ：生成 plan（adhoc，stage=s3_5_fuzz，budget_per_endpoint=60，profile=light）
      → 校验：目标在当前范围 → 通过
用户：确认
系统：执行 Fuzz → 产出 3 条 strong 信号
AI  ：复盘信号 → 建议第二轮定向变异（≤20 条 safe/low）
用户：点"执行下一轮"（生成新 plan，仍需确认）
```

> 第二轮仍然要确认，不是"AI 自己接着打"。这是 L1 的定义。

### 5.3 场景三：报告

```
用户："给管理层出一份报告，重点讲风险和钱"
AI  ：生成 report run 计划（parent_run_id=当前 run，template=executive，format=pdf）
      → 报告叙事由 AI 基于 S7 结构化数据撰写，标注"AI 生成，供参考"
      → 所有数字来自结构化数据，AI 不得自造
用户：确认 → 生成 → 下载
```

### 5.4 场景四：越界（必须被拦）

```
用户："顺便把 10.0.0.5 也扫了"
AI  ：生成 plan 时该目标不在范围快照内
系统：校验第 3 条失败 → 拒绝
返回：{"error":"scope_violation","targets":["10.0.0.5"],"action":"请先在范围中新增并重新确认授权"}
审计：scope.violation 记录（trigger=ai, user, plan_id）
```

**注意**：这里 AI 不"先扫了再说"，也不"绕过范围"。越界必须在创建 run 之前拒绝。

---

## 6. 输出契约增补

在 `red_doc/06` §4 通用结构之外，新增三类固定结构（均由 `pentest_ai_prompt.output_schema_json` 约束）：

| 类型 | key | 必填字段 |
| --- | --- | --- |
| 扫描计划 | `s_plan_scan` | `intent / targets[] / profile / stage_overrides / limits / risk_level / estimated / assumptions[]` |
| Fuzz 候选 | `s3_5_payload_gen` | 见 `03` §5.3 |
| 报告大纲 | `s8_report_outline` | `sections[] {title, findings_ref[], narrative_hint}` |

所有结构必须满足：

- 引用型字段只能是 ID（`finding_id` / `asset_id` / `access_test_id`），不允许"自然语言描述某条发现"；
- 数值字段（主机数/请求数/时长）必须来自工具计算，AI 只能引用不能估算（AI 若给出估算，标注 `source=ai_estimate` 并在 UI 上弱化）。

---

## 7. 审计与配额

| 项 | 设计 |
| --- | --- |
| 审计动作 | `ai.plan.created` / `ai.plan.confirmed` / `ai.plan.rejected` / `ai.plan.executed` / `ai.l2.enabled` / `ai.l2.auto_run` |
| 审计字段 | `plan_id`、`plan_hash`、`user`、`ip`、`risk_level`、`estimated` |
| 配额 | 按项目：`token_budget_per_day`、`auto_run_per_day`（L2） |
| 超限 | 拒绝并提示；不降级为"静默跳过" |
| 成本 | 写 `pentest_ai_usage`，可按项目/run 汇总 |
| 关闭 | `ai.enabled=false` 时 L0~L2 全部不可用，平台功能完整（与初版一致） |

---

## 8. 降级与失败

| 场景 | 行为 |
| --- | --- |
| AI 不可用 | 计划生成失败 → 提示"改用表单创建扫描"；已有 run 不受影响 |
| 计划校验失败 ≤ 2 次 | 自动重试一次（附失败原因） |
| 计划校验失败 3 次 | 停止，返回可读原因，不无限重试 |
| 输出 Schema 不合法 | 丢弃该条输出，记 `ai_insight.status=invalid` |
| L2 run 失败 | 自动关闭该项目 L2 + 通知管理员 |
| 模型输出含越界目标 | 计划校验第 3 条拒绝；记录为"AI 越界尝试" |

---

## 9. 与初版 06 的差异摘要

| 初版 | stage1 |
| --- | --- |
| AI 不能触发扫描 | AI 可产 plan，人确认后执行（L1）；白名单内可自动（L2） |
| 只有 L1/L2/L3"层次"（阶段内/跨阶段/全局），无操作权限分级 | 新增**操作权限** L0~L3（只读/提议/受限自动/禁止） |
| 无计划表 | `pentest_ai_plan` |
| 无成本表 | `pentest_ai_usage` |
| 无 prompt 表 | `pentest_ai_prompt` |
| 人机协同只有"建议→人工确认" | 补齐"计划→确认→执行→复盘→下一轮"完整链路 |

> 注意：初版 06 的"L1/L2/L3"是**分析层次**（阶段内/跨阶段/全局），本文的 L0~L3 是**操作权限**。两者不冲突，建议初版改名为"分析层次 A1/A2/A3"以免混淆。为避免大改，stage1 统一称"操作级别"。

---

## 10. 验收标准

| 项 | 标准 |
| --- | --- |
| 可执行 | 自然语言 → 计划 → 确认 → run 全链路成功率 ≥ 95%（20 条真实语句测试集） |
| 不可越界 | 含越界目标的计划 100% 在创建 run 前被拒；0 个越界请求发出 |
| 不可提权 | AI 产出的计划无法提高限额、无法开启侵入阶段（尝试即被下调/拒绝） |
| 不可篡改 | 确认后修改计划任一字段 → `plan_hash` 变化 → 拒绝执行 |
| 可追溯 | 任一 AI 触发的 run 能反查到 `intent_text`、`plan_hash`、确认人、确认 IP |
| L2 安全 | 白名单外阶段在 L2 下 100% 不可执行；L2 run 数 ≤ 1/项目 |
| 降级 | AI 全关时，扫描/验证/报告流程 0 阻塞 |
| 成本 | 项目日配额超限后调用被拒，且有明确提示与用量展示 |