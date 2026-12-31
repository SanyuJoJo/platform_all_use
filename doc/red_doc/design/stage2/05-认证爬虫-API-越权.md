# 05 认证爬虫、API 清单与越权

> 目标：用低权账号进入系统后，自动发现受保护页面/接口，并做可控的角色对比与越权验证。
> 对应功能：AC-01~AC-06。登录/会话见 `03`，请求工作台见 `04`，能力目录见 `07`。

---

## 1. 现状与目标

现状：

- S3 只爬登录前 HTML；SPA 根 URL 只 1 页；
- 未认证访问 `/mainPage/*` 等全部 403；
- 没有 API 清单、参数、角色可见性；
- S4.5 越权靠手工 Cookie，资源为空时不知道测什么。

目标：

```text
role_a 登录 → 爬菜单/页面/接口 → API 清单（方法/参数/角色）
→ 角色矩阵（anon/role_a/role_b/admin）→ 疑似越权 → 人工确认 → 发现/报告
```

---

## 2. 认证爬虫

### 2.1 种子

| 来源 | 示例 |
| --- | --- |
| 登录后首页 | `/mainPage/index`、`/dist/index.html` |
| 菜单接口 | `/mainPage/getMenuListByUserRole` 返回的路径 |
| JS 路由 | bundle 中的 `path:`/`component:` |
| XHR/fetch | 登录后页面实际请求 |
| 认证面 | 登录页跳转目标 |
| 手工添加 | 用户输入入口/API |

### 2.2 行为

- 使用指定 `auth_session`/role；
- 只发 GET/HEAD（P0）；POST/JSON 从 XHR 捕获或导入，不主动枚举写操作；
- 同源/范围约束；跨域子资源只记录不抓；
- 页面预算/深度/请求预算沿用方案；
- 识别并跳过 logout/delete/powerOff/reboot 等破坏性链接；
- 登录页/验证码/错误页不进入资产/接口；
- 会话失效 → 重登 1 次；仍失败 → 停止并写覆盖原因 `auth_expired`；
- 每页记录：URL、状态、标题、菜单、XHR、表单、截图（可选）。

### 2.3 SPA/JS

- 静态解析（`02`）提供路由/API 候选；
- 浏览器 Worker 可渲染并捕获 XHR（P1）；
- 不执行页面中的任意操作（点击按钮需人工确认）；
- 对 hash 路由：记录 `#/path`，但请求仍以实际 API 为准。

---

## 3. API 清单

### 3.1 字段

```json
{
  "id": "api_...",
  "method": "GET",
  "path": "/mainPage/getMenuListByUserRole",
  "url": "https://10.100.61.210/mainPage/getMenuListByUserRole",
  "source": ["crawl", "js_static"],
  "params": [
    {"name": "roleId", "location": "query", "type": "string", "sample_masked": "1"}
  ],
  "auth_required": "yes",
  "observed": {
    "anon": {"status": 403, "length": 0},
    "role_a": {"status": 200, "length": 1024},
    "role_b": null,
    "role_admin": null
  },
  "risk_tags": ["idor_candidate", "sensitive"],
  "confidence": "high",
  "first_seen": "...",
  "last_seen": "..."
}
```

### 3.2 去重与合并

- 去重键：`method + normalized_path`；
- 路径参数：`/user/1` 与 `/user/2` 默认不同；识别数字/UUID 后提供“归一化为 `/user/{id}`”候选（不自动合并）；
- 查询参数：按名称排序，值脱敏；
- 多来源保留数组；
- 与扫描 endpoint 关联：`endpoint_id` 可空。

### 3.3 参数发现

| 来源 | 方法 |
| --- | --- |
| URL query | 解析 |
| 表单 | `input/select/textarea` name |
| JSON body | 从 exchange/示例解析 key |
| Header | 常见 `X-*`/`Authorization`/`AuthToken` |
| Path | 数字/UUID/日期段 |
| OpenAPI/HAR | 导入 schema/示例 |
| JS | `params:{...}`/模板字符串 |

参数必须标注：位置、类型、是否必填（若可知）、示例（脱敏）、是否加密。

### 3.4 认证可见性

- 对每个 API 先发 `anon`（无会话）基线；
- 若 401/403/302 登录 → `auth_required=yes`；
- 若 200 → 可能公开，需人工确认是否敏感；
- 记录状态/长度/关键字，供角色矩阵。

---

## 4. 角色矩阵

### 4.1 测试流程

```text
选择 API 集（默认：认证后发现的全部；可筛选高价值）
  │
  ├─ 基线：anon（无会话）
  ├─ role_a（低权）
  ├─ role_b（同权不同用户，可选）
  └─ role_admin（管理员，可选）
  │
对比：状态码 / 长度 / 关键字 / 相似度 / 响应时间
  │
结论：expected / suspicious / needs_human / untested
```

### 4.2 判定规则（默认只读）

| 场景 | 结论 |
| --- | --- |
| anon 403，role_a 200 | 正常受保护 |
| anon 200 且内容含敏感数据 | 未授权访问（high） |
| role_a 200，role_b 200，内容相同且属于 B 的资源 | 水平越权疑似 |
| role_a 403，role_admin 200 | 正常垂直隔离 |
| role_a 200 访问 admin 接口 | 垂直越权疑似 |
| 状态相同但长度/关键字差异大 | needs_human |
| 目标不可达/版本不一致 | untested |

规则：

- 默认只读 GET/HEAD；
- 写操作（POST/PUT/DELETE）需审批，且默认不执行；
- 同一请求最多每角色 1 次；不枚举；
- 结论默认 `suspected`，人工确认后才成为 Finding；
- 证据必须保存每个角色的 exchange。

### 4.3 矩阵 UI

```text
API / 角色                 anon    role_a   role_b   role_admin
/mainPage/getMenuList      403     200      200      200
/systemManage/getUsers     403     403      403      200
/cert/download?id=1        403     200*     200*     200
```

- `*` 表示疑似越权/需人工；
- 点击单元格看请求/响应/diff；
- 支持按“差异/高风险/未测”筛选；
- 导出 CSV/JSON（脱敏）。

---

## 5. IDOR 与强制浏览

### 5.1 IDOR

- 从 API/响应提取资源 ID：数字、UUID、订单号、文件名；
- 在授权范围内做**有限**替换（默认每个资源 ≤5 个候选）；
- 对比不同角色/不同 ID 的响应；
- 只读 GET；写操作不自动；
- 证据：原请求、替换后请求、响应差异、资源归属判断；
- 结论需人工确认“是否真的越权”。

### 5.2 强制浏览

- 从菜单/JS/历史提取隐藏路径；
- 用内置小字典（≤100 条）做只读探测；
- 命中 200 且非 fallback → 标记“隐藏入口”；
- 遵守 QPS/预算/熔断；
- 不扫描未授权路径。

### 5.3 批量赋值/参数污染

- 对 JSON body 增加常见敏感字段（role/isAdmin/tenantId）做只读观察；
- 只在测试账号/授权范围；
- 命中差异 → 疑似，需人工。

---

## 6. 测试用例生成

按 API/角色/风险生成 WSTG 映射用例：

```json
{
  "id": "tc_...",
  "api_id": "api_...",
  "wstg": "WSTG-ATHZ-01",
  "title": "验证 role_a 是否可访问管理员接口",
  "method": "GET",
  "url": "...",
  "roles": ["role_a", "role_admin"],
  "status": "not_started|running|done|blocked",
  "finding_id": "",
  "evidence_ids": []
}
```

规则：

- 只生成“可执行、只读、范围明确”的用例；
- 写/破坏性用例默认不生成，需人工创建；
- 用例进入项目“测试剧本”清单（`13`）；
- 完成为 done 的用例计入覆盖率；blocked 必须写原因。

---

## 7. 数据模型

### 7.1 `pentest_api_spec`

见 `02` §4.2；增加 `endpoint_id`、`risk_tags_json`、`observed_json`。

### 7.2 `pentest_role_matrix_result`

| 字段 | 说明 |
| --- | --- |
| `id/project_id/api_id` | |
| `role_key` | anon/role_a/role_b/role_admin |
| `status_code/length/similarity` | |
| `exchange_id` | 证据 |
| `verdict` | expected/suspicious/needs_human/untested |
| `reason` | |
| `confirmed_by/confirmed_at` | |
| `finding_id` | 提升后 |

唯一：`(project_id, api_id, role_key, attempt)`。

### 7.3 `pentest_crawl_session`（可选）

复用 `operator_session`（mode=`browse`）+ `auth_session`；爬取统计写 `stats_json`，不新建表。

---

## 8. 接口

```http
POST /api/v1/pentest/projects/:id/auth-crawl
GET  /api/v1/pentest/projects/:id/api-inventory
GET  /api/v1/pentest/api-inventory/:id
POST /api/v1/pentest/api-inventory/:id/role-matrix
GET  /api/v1/pentest/projects/:id/role-matrix
POST /api/v1/pentest/role-matrix/:id/confirm
POST /api/v1/pentest/api-inventory/:id/idor
POST /api/v1/pentest/projects/:id/test-cases/generate
GET  /api/v1/pentest/projects/:id/test-cases
```

`auth-crawl` 请求：

```json
{
  "auth_profile_id": "aut_...",
  "role_key": "role_a",
  "max_pages": 300,
  "max_depth": 3,
  "max_requests": 2000,
  "include_api": true,
  "capture_xhr": true
}
```

---

## 9. 61.210 验收

| 项 | 期望 |
| --- | --- |
| 登录 | role_a 登录成功（使用测试账号） |
| 页面 | 至少 3 个受保护页面 |
| API | ≥20 个 `/mainPage/*`、`/systemManage/*` 接口 |
| 参数 | 每个接口有方法/路径/参数/来源 |
| 角色 | 标出 anon 403 / role_a 200 / admin 200 差异 |
| 高价值 | `/cert/download`、`/logAudit/*`、`/netManage/*` 进入清单 |
| 证据 | 每个矩阵单元格可回点 exchange |
| 安全 | 不执行写操作；不枚举破坏性接口 |

---

## 10. 验收清单

- [ ] 认证爬虫可用 role_a 爬取登录后页面；
- [ ] API 清单可去重、合并来源、展示参数；
- [ ] 角色矩阵可跑 anon/role_a，role_b/admin 可选；
- [ ] 疑似越权可人工确认并提升为发现；
- [ ] IDOR 只读、有限、可停；
- [ ] 测试用例映射 WSTG，状态/证据完整；
- [ ] 报告能引用 API 清单/角色矩阵/未测项；
- [ ] 全流程范围/出口/限速/审计可用。
