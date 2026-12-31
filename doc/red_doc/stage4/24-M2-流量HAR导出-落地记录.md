# 24 M2 流量 HAR 导出

> 定位：在 JSONL 导出之外补齐 HAR 1.2 导出，便于用浏览器 DevTools/Charles 打开分析。
> 状态：2026-12-10 已实现；后端测试、前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| HAR 1.2 生成 | ✅ | `format=har`，log.version=1.2 |
| JSONL 保持 | ✅ | `format=jsonl` 为默认 |
| 请求/响应头 | ✅ | 从 `req_headers_json/resp_headers_json` 还原 |
| 元数据扩展 | ✅ | `_pentest` 带 session/record/敏感度/脱敏状态/artifact 引用 |
| 前端入口 | ✅ | 当前筛选列表“导出 HAR/JSONL” |
| 正文边界 | ✅ | HAR 不内联正文，只保留 artifact 引用 |

---

## 2. 接口

```text
POST /pentest/traffic/export
{ "project_id": "p1", "session_ids": ["..."], "format": "har" | "jsonl" }
→ { "id": "tex_x", "format": "har", "artifact_id": "art_x", ... }
```

下载：

```text
GET /pentest/artifacts/:artifact_id/download
```

- 只允许 `jsonl` / `har`；其他格式 400；
- 不传 `format` 默认 `jsonl`；
- 导出文件 7 天过期（沿用 `pentest_traffic_export.expires_at`）；
- 需要 `pentest:traffic:export`。

---

## 3. HAR 结构

```json
{
  "log": {
    "version": "1.2",
    "creator": {"name": "pentest-platform", "version": "v1"},
    "entries": [{
      "startedDateTime": "...",
      "time": 0,
      "request": {"method": "GET", "url": "...", "httpVersion": "HTTP/1.1", "headers": []},
      "response": {"status": 200, "statusText": "OK", "headers": [], "content": {"size": 1234, "mimeType": "text/html"}},
      "cache": {},
      "timings": {"send": 0, "wait": 0, "receive": 0},
      "_pentest": {
        "session_id": "...", "record_id": "...", "seq": 1,
        "sensitivity": "normal", "redaction_state": "metadata_only",
        "req_body_artifact_id": "...", "resp_body_artifact_id": "..."
      }
    }]
  }
}
```

- headers 兼容 `map[string]string` 与 `map[string][]string`；
- 不内联正文，避免导出变成证据正文外泄通道；
- `_pentest` 为自定义字段，标准 HAR 阅读器会忽略。

---

## 4. 前端

流量会话筛选条新增：

- **导出 JSONL**：当前列表（最多 200 条会话）
- **导出 HAR**：同上

流程：生成 export → 取 `artifact_id` → 下载 artifact → 保存 `traffic-*.jsonl/.har`。

PCAP/Keylog 仍走拦截页原有下载入口。

---

## 5. 验证

```text
cd backend-go
go test ./internal/pentest/ ./internal/migrate/ ./internal/modules/menu/ ./internal/modules/route_perm/ ./internal/modules/auth/ -count=1
# 全部 ok

cd frontend
npx vue-tsc --noEmit   # 通过
npx vite build         # ✓ built in 1m 13s
```

新增 `TestBuildTrafficHAR`：

- 1 条记录生成 1 个 entry；
- request method/url 正确；
- response status 正确。

---

## 6. 未完成

- HAR 中正文 artifact 的可选内联（需独立正文权限与脱敏确认）；
- 导出历史列表/过期清理 UI；
- 导出文件下载审计与一次性 token；
- 大流量导出分片。

---

## 7. 回滚

- `format` 参数向后兼容；旧调用默认 JSONL；
- 前端 HAR 按钮可单独撤下；
- 不改表结构，导出记录表沿用 `pentest_traffic_export`。
