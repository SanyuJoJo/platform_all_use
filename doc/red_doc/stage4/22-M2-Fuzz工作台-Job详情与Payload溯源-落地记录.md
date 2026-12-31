# 22 M2 Fuzz 工作台：Job 详情与 Payload 溯源

> 定位：把 Fuzz 从“任务/结果平铺”升级为单 Job 可下钻：预算、统计、信号、基线差异与 payload 原文。
> 状态：2026-12-10 已实现；前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| Job 详情抽屉 | ✅ | 状态、参数、入口、执行、强度、预算、WAF |
| 任务统计 | ✅ | stats_json 原地展开 |
| 信号列表 | ✅ | 按 job_id 拉取 weak/strong 结果 |
| 基线 diff | ✅ | 基线→当前 状态码、长度、相似度 |
| Payload 溯源 | ✅ | 点击查看完整 payload 原文 |
| 证据/路径 | ✅ | evidence_id / network_path_id |
| 转 S5 提示 | ✅ | 明确 strong 已转 suspected，复现到发现/S5 |

---

## 2. 页面

任务表新增“详情”操作，打开 Job 抽屉：

```text
状态 / 参数 / 位置 / 入口 / 执行 / 强度
预算 sent/budget · 信号数 · WAF 命中
stats_json
信号与基线对比表：
  signal | param | category | baseline→current | similarity | payload | evidence/path
```

- 信号通过 `GET /fuzz/results?project_id=&job_id=` 拉取，最多 500 条；
- 点击 payload 打开完整原文对话框；
- 只读展示，不新增执行入口。

---

## 3. Payload 溯源

`PentestFuzzResult.payload_ref` 保存实际发送的 payload 文本。Job 详情中：

- 表格展示截断值；
- 点击后用 `<pre>` 展示完整 payload；
- 同时展示 `baseline_code/baseline_len` 与当前 `status_code/length`，便于判断“是否真的异常”；
- `similarity` 辅助判断响应是否只是回显/模板变化；
- `evidence_id` 与 `network_path_id` 可继续到证据/路径。

---

## 4. 与 S5 的边界

- Job 详情不直接执行“复现/写操作”；
- strong 信号在 S3.5 已转成 `suspected` 发现；
- 复现、判定与证据仍走发现详情或 S5 验证；
- 保持 stage2 的只读 GET / fail-closed / 证据边界。

---

## 5. 验证

```text
cd frontend
npx vue-tsc --noEmit   # 通过
npx vite build         # ✓ built in 40.67s
```

本次为前端下钻，不新增后端接口/表结构；既有 `ListFuzzResults(job_id)` 已满足。

---

## 6. 未完成

- 预算/信号流图（按 payload 类别/时间）；
- 基线 diff 并排响应正文；
- payload 风险等级与审批状态联动；
- “送去 S5”一键创建验证任务（需产品确认 S5 入口）；
- Job 导出 JSONL。

---

## 7. 回滚

- 仅前端新增抽屉/列；撤掉“详情”列与抽屉即可；
- 不影响既有 Fuzz 任务、结果、语料库与审批。
