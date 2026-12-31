# 23 M2 流量 JSONL 导出与 AI 计划人读

> 定位：补齐流量 JSONL 导出入口，并把 AI 计划从“原始 JSON”升级为人读抽屉 + 浏览器端哈希校验。
> 状态：2026-12-10 已实现；前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 流量 JSONL 导出入口 | ✅ | 导出当前筛选列表，生成 artifact 后下载 |
| PCAP/Keylog | ✅ | 复用既有拦截页下载入口 |
| AI 计划人读抽屉 | ✅ | 类型/预设/目标/阶段/原因/参数 |
| 规则提示/风险 | ✅ | warnings / risk_notes 高亮 |
| 计划哈希校验 | ✅ | 浏览器 SHA-256 与 plan_hash 对比 |
| 原始 JSON | ✅ | 抽屉内保留完整 plan_json |
| draft 操作 | ✅ | 抽屉内确认/拒绝 |

---

## 2. 流量 JSONL 导出

“流量会话”筛选条新增：

```text
导出当前列表 JSONL
```

流程：

1. `POST /traffic/export`，传 `project_id` + 当前列表 `session_ids`；
2. 后端生成 `traffic_export` artifact；
3. 前端用 `artifact_id` 调 `GET /artifacts/:id/download`；
4. 下载 `traffic-<project>-<ts>.jsonl`。

限制：

- 只导出当前筛选列表（最多 200 条会话）；
- 导出内容只含元数据/摘要与 artifact 引用，不含正文；
- 需要 `pentest:traffic:export`；
- PCAP/keylog 仍走拦截页原有下载。

---

## 3. AI 计划人读

“计划草案”表点击“查看计划”打开抽屉：

- 元信息：状态、类型、预设、目标、阶段、父 Run、生成人/时间、原因、确认人；
- 规则提示：`warnings` 黄色提示；
- 风险：`risk_notes` 红色提示；
- 参数：`params` 格式化 JSON；
- 原始计划 JSON；
- 草稿状态可直接确认/拒绝（仍受 `pentest:ai:use` 控制）。

### 哈希校验

- 后端 `plan_hash = SHA-256(plan_json)`；
- 前端用 `crypto.subtle.digest('SHA-256')` 计算并对比；
- 显示“哈希一致/不一致”；
- 确认计划时后端仍会再次校验哈希、范围与出口，前端校验只用于提前发现问题。

---

## 4. 验证

```text
cd frontend
npx vue-tsc --noEmit   # 通过
npx vite build         # ✓ built in 45.44s
```

本次为前端入口/展示，不新增后端表结构；复用既有 traffic export 与 AI plan hash。

---

## 5. 未完成

- HAR 导出（当前只有 JSONL/PCAP/keylog）；
- 导出历史列表与过期清理 UI；
- AI 计划的“引用/推测”逐条标注；
- 计划参数 diff 高亮；
- 计划确认前的二次确认弹窗与审批流。

---

## 6. 回滚

- 流量导出按钮/前端调用可单独撤下；
- AI 抽屉为前端替换原 JSON 弹窗，撤掉后仍可查看原始 JSON；
- 不改后端接口与数据结构。
