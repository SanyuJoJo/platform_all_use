# 04 AuthCrawl、浏览器爬取与 JS/API 提取

> 对应：P0-2 的爬虫侧修复、P1-3 登录 API 推断的数据源、P1-7（认证爬虫/API 清单）、建议 2（AuthCrawl with Cookie/AuthToken）、建议 3（JS 提取降噪 + HAR/OpenAPI 导入）、P2-8（JS 碎片误报）。
> 根因证据：`stage2_crawl.go:39-43,98-185,244-305`（纯正则、拉取后截断、逐请求落库）、`auth_surface.go:39-117`（URL 不区分页面/API，API 无参数结构）。

---

## 1. 设计目标

1. **带会话爬取**：使用 `IdentityContext`（Cookie/Bearer/Header/导入会话）访问受保护页面与 API，所有请求受区间/限速/锁定/预算约束；会话失效立即停。
2. **SPA 可覆盖**：静态 HTML/JS 解析为主，可选无头浏览器（执行 JS、捕获 XHR/fetch、动态 DOM、路由变化），**所有浏览器请求经 Guard**。
3. **JS 提取从“正则猜字符串”升级为“词法扫描 + 上下文 + 证据 + 置信度”**：丢弃 `%5D;var` 代码碎片，保留 wrapper/配置里的业务路径（含 61.210 的 `(0,X.he)("/path"` 形态）。
4. **导入即资产**：HAR 1.2 / OpenAPI 3.x / Postman v2.1 / curl 导入与爬取结果统一进入 API 资产模型（方法/路径/参数/认证要求/角色观测/风险标签/业务域/置信度/证据）。
5. **可审计可恢复**：来源、artifact/片段哈希、Job 进度/断点、去重幂等、预算与停止原因都落库。

---

## 2. 爬虫双模式

### 2.1 模式与选择

| 模式 | 实现 | 何时用 | 请求类型 |
| --- | --- | --- | --- |
| `static`（默认） | 复用/重写 `CrawlProject`：HTML 链接/表单/脚本 + JS 静态解析 | 大多数站点；先跑静态足够 | GET（后续 `include_js` 仍 GET）；不在爬取阶段发 POST |
| `browser`（可选，开关 `browser_crawl`） | `BrowserDriver` 接口 + 独立 worker（无头 Chromium；Playwright 或 CDP 适配器二选一，隔离进程） | SPA/动态路由/前端加密发现；静态提取不足时人工或自动提示 | 页面导航 GET + 页面自身触发的 XHR/fetch（受 Guard 约束；详见 §2.4） |

自动建议：静态结果中 HTML 正文很少、出现 `webpackChunk*`/bundler 特征、或认证面/API 数量低于阈值时，在 crawl 结果里给出 `suggest_browser:true`，不自动无限升级；由用户选择或项目策略允许 `mode=auto`（静态后满足条件才启动 browser 子任务）。

### 2.2 静态爬虫流程

```text
输入：project_id, operator_session_id, identity(role), seeds?, max_pages(≤200), max_requests(≤500), include_js, scope snapshot
1. 校验 session/project/scope/egress；JobContext 绑定
2. 生成 seeds：资产 URL、既有 endpoint、认证面/API URL（沿用 stage2CrawlSeeds，去重、同主机限制）
3. soft-404/fallback 基线：随机路径请求一次（每主机一次，hash/长度/内容类型记录）
4. BFS 队列：
   Check → RateLimit → Guard → StreamFetch(GET, maxBytes per content-type)
   → 解析：
       HTML：链接/action/script src/meta refresh → 入队（同主机、预算内）
       JS：提取 API 候选（见 §3）
       其他（JSON/XML/文本）：API 响应样例提取资源/参数线索（不主动入队）
   → ExchangeBatchWriter 缓冲；Job 进度节流更新
5. include_js：对发现的 script src 同样 StreamFetch → artifact → 解析器按块扫描；每个 JS 只抓一次（跨页去重）
6. fallback 判定：对每个候选 URL 的响应与随机基线比较 hash/长度/content-type/keywords，标记 `fallback`
7. 更新 API 清单/认证面/API 候选/覆盖；flush；写结果摘要与 stop_reason
```

- **预算**：`max_pages` 默认 30、上限 200；`max_requests` 默认 maxPages×4、上限 500；`max_js_bytes` 默认 16MB/文件、总 JS 上限 64MB（可配）；总时长默认 600s。
- **同主机**：保持现有“只爬同主机”策略（子域需显式允许）；重定向跟踪每跳过 Guard 且最多 3 跳。
- **多角色**：可指定一个 identity 爬取；多角色爬取由多次 Job 或矩阵阶段完成（避免同一队列混会话导致污染）。
- 结果摘要（兼容旧字段 + 新增）：`pages, requests, js_files, js_bytes, api_specs, api_candidates, surfaces, skipped, errors, fallback_suspected, stop_reason, suggested_browser, duration_ms`。

### 2.3 浏览器爬取（可选增强）

**目标**：解决 Vue/React/Webpack SPA 只靠静态 HTML 看不到的页面/接口/路由；但不绕过安全边界。

**架构**：

```text
Job(worker) → BrowserDriver（独立进程/容器，受控）
  - 输入：seed URL、identity 的 headers/cookies/storage（经服务端注入，不写日志）、预算、scope 允许列表/拒绝列表、速率
  - 通信：本地 Unix socket/HTTP（仅 localhost），任务 JSON 下发，事件流回传
  - 网络出口：浏览器强制使用平台提供的本地代理（HTTP CONNECT/显式代理），由代理层执行 ScopeGuard/RateLimit/Egress；
    驱动层同时通过 CDP Network.requestWillBeSent 做第二道 URL 检查，越界直接 abort 并上报
  - 采集事件：navigation, request(XHR/fetch/document/script), response(状态/头/content-type/length/哈希采样), DOM links/forms/routes, localStorage/sessionStorage 键名（不导出值除非人工导入会话）
  - 限制：无文件下载（除显式 package_analyze）、不自动提交表单、不允许弹窗/打印/摄像头/剪贴板；禁 devtools 外连；单页超时 15s；总预算复用 Job
  - 清理：任务结束销毁 browser context
```

- **注入会话**：Cookie（`Network.setCookie`/context cookies）、localStorage 项（按需由用户显式提供 `storage_state` 或登录宏后由浏览器执行登录流程一次；登录流程仍走统一 LoginEngine/人机交互）；不把服务端 token 暴露给页面 JS 以外的域（按 URL 域严格匹配）。
- **范围**：只访问 scope 内 URL；第三方 CDN 域名默认不抓内容（可配置允许静态资源域，仍仅 GET 且不提取为目标 API）；外部登录/SSO 域名若不在范围则页面加载被阻止并记 blocker。
- **提取**：从 CDP 捕获的 request URL/method/postData（JSON/form 参数结构）、响应 JSON 样例、DOM/route（hash/history 路由）；统一送 API 资产化器（与静态共用归一化/置信度）。
- **降级**：浏览器不可用/启动失败/资源超限 → Job 状态 `partial`（`browser_failed`）+ 继续静态结果；不会导致整个扫描失败。
- **默认关闭**：`browser_crawl` 功能开关 + 权限（`pentest:crawl:browser`）+ 项目设置允许；测试环境先以 Juice Shop/自建 SPA 验证范围拦截。

### 2.4 爬取与 Guard 的统一

- 所有请求（包括静态页、JS、浏览器 XHR、重定向）必须经 `RequestPipeline`；浏览器必须强制走本地代理，不能仅靠驱动层检查（防页面 JS 绕过/iframe/Worker 请求）。
- 越界拦截记录 `blocked_out_of_scope` 到 Job 事件（含 URL/来源），不写 exchange 正文；保留审计用于证明范围控制。
- 不自动点击危险按钮（文本匹配 delete/deleteAll/reboot/logout/删除/重启等默认跳过并记录）；表单不提交，除非作为 Probe/Login 显式动作。

---

## 3. JS 提取：从正则到词法+上下文+置信度

### 3.1 现状问题（61.210 实测）

- 现正则 `jsURLRe = ["']((?:https?://|/)[^"'\\\s<>]{2,300})["']` 匹配任意引号字符串，`isPlausibleRef` 只排除空格/括号/引号等；编码后的 JS 代码片段 `.../dist/utils/%5D;var...` 无空格因此通过 → 生成“疑似未授权访问”误报 finding。
- 同时真正有价值的路径以 wrapper 形式出现：`(0,X.he)("/mainPage/getConfigInfo")`、`(0,X.v_)("/systemManage/setSshIp")`；字符串本身被匹配到但可能被后续噪声淹没/归并到 13 条里。
- 只写 GET、无参数结构、无证据位置，全部 `auth_required=unknown`。

### 3.2 提取管线

```text
JS bytes/stream (artifact)
 1. 预处理：
    - 规范化转义：\/ → / ；\u002F 等 \uXXXX 解码；\x2F 解码；HTML 实体 &amp; 等
    - 去除注释？（保留位置偏移；词法扫描器内处理）
    - sourceMappingURL 注释提取；若同源且存在 .map 且策略允许，解析 sourcesContent 作为额外来源（标记 source=sourcemap；仅在范围内请求）
 2. 词法扫描（自研或引入纯 Go JS/TS lexer，禁止 eval）：
    - 正确跳过字符串/模板字符串/注释/正则字面量；产出一组 StringLiteral{value, raw, start, end, prevTokens, nextTokens}
    - 模板字符串：拼接静态片段，保留 `${...}` 占位为参数模板
 3. 候选归一化：
    - 解码 URL（最多 2 次避免二次编码绕过不必要）；trim；
    - 接受：绝对 http(s) URL、以 / 开头的路径、相对路径（需在调用上下文出现且含 / 或 api 词）
    - 拒绝：长度<2 或 >500；包含空白/控制字符/未编码引号/分号/方括号/反斜杠；解码后出现 var/function/return/=>/`javascript:`/`data:`；含常见压缩代码模式（`%5D`, `%5B`, `;var `, `}}`, `.js.map` 当片段而非资源）；纯静态资源路径 js/css/png/jpg/svg/ico/woff/map 不进 API 候选（进静态/资源清单）
    - 形态分：`api_shape`（≥2 段路径，或命中已知前缀 `/api|/login|/auth|/user|/mainPage|/systemManage|/admin|/cert|/logAudit|/netManage|/inspection|...`）、`asset_shape`、`route_shape`（SPA route 无 API 前缀且无调用上下文）
 4. 上下文识别（prev/next token 窗口）：
    - HTTP 客户端/包装器调用：fetch/axios/request/ajax/useRequest/`(0,<ident>)("/path`/`Object(x.y)("/path` 等；前一个 token 是 `(` 且更前是标识符/成员表达式 → wrapper
    - 方法名推断：`.get/.post/.put/.delete/.patch`、`method:"POST"`、`type:"get"` 邻近；否则默认 `GET?`（未观测，不冒充已确认）
    - 对象配置：`url:`/`baseURL:`/`api:`/`action:`/`path:` 键值；参数对象中的 query/body 字段名（字面量 key）
    - 路由：Vue router path/name、React Router path、hash 路由 → 归入 pages/routes（不是 API，但可供浏览器爬取种子）
 5. 评分与证据：
    confidence = high：wrapper/配置上下文 + api_shape + 范围内
                 medium：字符串为 api_shape 且非噪声但无上下文
                 low：仅像路径/静态/路由
    保存 evidence_json：{artifact_id, source_url, byte_offset, snippet(≤200), context_kind, decoded_from}
 6. 去重与产出：
    - 规范化 URL（去 `#fragment`、默认端口、路径尾部 slash 统一策略、query 参数名排序保留占位）；
    - 按 (project, method候选, url_hash) 合并；保留多条 evidence；
    - high/medium 写 API 候选/清单；low 写 `pentest_api_candidate` 或丢弃（不进 finding 自动生成）。
```

### 3.3 61.210 验收样例

对 `app.js`（693KB）与 `chunk-vendors.js`（5.16MB）提取：

- 必须命中（≥38 个业务路径，含）：
  `/login/login`、`/login/getPublicKey`、`/login/getRandomNumber`、`/login/getCopyright`、`/login/ssoLogin`、`/login/downloadCNG`、`/login/downloadGM3000`、`/mainPage/getMenuListByUserRole`、`/mainPage/getConfigInfo`、`/mainPage/getWarnInfo`、`/systemManage/getSshdInfo`、`/systemManage/setSshIp`、`/systemManage/addSshBlackWhite`、`/systemManage/uploadLicense`、`/netManage/toNetTool`、`/netManage/getAllIp`、`/cert/download`、`/cert/uploadCertFile`、`/logAudit/downLoadFile`、`/inspection/report/download`、`/netManage/downloadExt`、`/remoteManage/download` 等（以实测 38 候选为准，验收允许 ± 与人工核对清单一致）。
- 必须为零：包含 `%5D`/`;var`/`}}`/`function`/`=>` 或乱码截断的 API 标题/路径；
- wrapper 形态 `(0,X.he)("/path"` 被识别为 `context_kind=wrapper_call`，置信度 high；
- 静态资源 `.js/.css/.map/.png` 不进入 API 业务清单，进入静态/资源清单；
- 普通前端字符串（如 app.js 中的文案/配置）不产生 `generic_secret` 高置信 finding（见 §5）。

### 3.4 参数与方法推断

- 从 HTTP 调用上下文/对象参数提取：
  - query 参数：字符串模板 `?a=1`、`params: { page, size }`、URLSearchParams append；
  - body 字段：`data: { userName, userPwd, userPIN, userLoginMode }` JSON key 名；
  - path 参数：`/user/${id}`、`/user/{id}`、`:id` → 记 `param_in=path`；
- 无上下文时参数留空并标记 `params_inferred=false`；导入（OpenAPI/HAR）可用 schema/真实请求补全参数类型/位置/示例（脱敏）。
- 方法：若只有字符串且无调用上下文，`method="GET"`（候选）并 `method_confidence=low`；有 `.post`/`method:"post"` → POST high；爬取阶段只对 GET/HEAD 发请求，POST 等不主动验证（避免写操作），只在 API 清单展示。

---

## 4. 导入：HAR / OpenAPI / Postman / curl

### 4.1 统一模型

- 导入任务 `POST /projects/:id/imports`（multipart/文件或 JSON 文本）：`format=auto|har|openapi|postman|curl`、`source_name`、`options{host_filter, create_exchanges, promote_api, scope_strict}`。
- 新增 `pentest_surface_import` 记录：`id, project_id, format, source_name, source_sha256, bytes, entries_total, entries_imported, entries_skipped, out_of_scope, summary_json, created_by, created_at`；幂等键 `(project_id, format, source_sha256)` 重复导入默认返回已有摘要或 `force=true` 重新合并。
- 导入过程中每一条 URL 都过 `ScopeGuard`；范围外默认跳过并计数（不报错中断）；敏感头/正文按现有脱敏规则处理后才落 exchange；HAR 中的密码/Cookie 不落明文（仅保存脱敏摘要，若用户显式选择“创建会话”见 `02 §4`）。

### 4.2 格式解析要点

| 格式 | 解析 | 产出 |
| --- | --- | --- |
| HAR 1.2 | `log.entries[]`：request(method,url,queryString,headers,postData)/response(status,headers,content,content.text) | 每 entry → 去重 exchange（`source=import_har`, 响应正文 >阈值走 artifact；敏感字段脱敏）；URL → API spec（method/path/params 位置）；Host 过滤；`startedDateTime` 保留为观察时间；大 content 截断/仅元数据 |
| OpenAPI 3.0/3.1（JSON/YAML） | `paths`+`servers`+`components.schemas`；parameters（path/query/header/cookie）、requestBody schema、responses schema 字段名 | API spec（method/path/params 类型/required/示例脱敏）；无真实请求则 `observed={}`；servers 与 scope 匹配才合并；支持 base path 变量填充默认值并标记待确认 |
| Postman v2.1 | `item` 递归 → `request.method/url.raw/query/body`、headers、auth 类型（不导入 secret 值） | API spec + 可选示例请求；环境变量 `{{var}}` 保留占位/用 sample 替换并标记 |
| curl | 解析 `-X/-H/-d/--data-urlencode/--data-binary/-F`、URL、Cookie（脱敏存 hint） | 生成单条可重放 exchange 草稿/API spec；复杂 shell 转义用安全解析（不执行 shell） |

### 4.3 与爬取合并

- 合并键：`(project_id, method, url_hash)`（URL 归一化：scheme/host 小写、默认端口去除、path 保留大小写、query 参数排序/变量占位）。
- 合并策略：参数取并集（保留来源）；source_json 数组累加；observed 保留最近/最可靠（真实 exchange > HAR > OpenAPI 声明）；confidence 取高；证据保留多条。
- 导入产生 `api_specs` 可直接进入 AuthzMatrix/Probe 候选（标记来源），也可在前端“API 清单”按来源/域/认证要求筛选。

---

## 5. 密钥/敏感信息扫描降噪（P2-8 联动）

现有 `secret-findings` 把 app.js 普通字符串当 `generic_secret` 误报。设计：

- 规则分级：高置信规则（私钥块 `-----BEGIN ... PRIVATE KEY-----`、云 AK 格式+校验、`Authorization: Bearer` 真实 token 形态、带上下文赋值的 password/secret 且熵阈值且长度≥12）→ 候选 finding；
- 中置信（URL 内 user:pass@、长高熵串但无上下文）→ 仅记录 `pentest_secret_finding(confidence=low/medium)` 列表，不自动建 finding；
- 降噪排除：前端源码常见词、i18n 文案、`sourceMappingURL`、模板占位、示例值、UUID/哈希/颜色/base64 图片、连续重复字符；
- 与 artifact 关联（artifact_id + byte_offset + snippet 脱敏）；确认需要人工。验收：61.210 `secret-findings/scan` 不再自动生成 2 条 `generic_secret` 发现（或仅低置信列表、finding 数 0）。

---

## 6. API 资产化模型（补充 `11`）

在现有 `pentest_api_spec` 基础上扩展：

| 字段 | 说明 |
| --- | --- |
| `domain_group` | 路径第一段/业务域（`/mainPage`、`/systemManage`、`/cert`…）；导入/爬取时生成 |
| `source_kind` | `crawl_js/static/import_har/import_openapi/postman/curl/browser/manual` |
| `confidence` | `high/medium/low`；低置信默认在 UI 折叠 |
| `evidence_json` | 多条 `{artifact_id, exchange_id, source_url, snippet, byte_offset, decoder}` |
| `discovery_job_id` | 产生该记录的 Job |
| `params_json` | 结构化为 `[{name, in, type, required, sample_masked, inferred}]`（兼容旧格式数组的读取） |
| `auth_required` | `unknown|required|optional|none`（由匿名/会话探测填充，未探测保持 unknown） |
| `observed_json` | 最近观测：状态/长度/角色结果/首次响应摘要 |
| `risk_tags_json` | 自动标签：`has_id_param`,`file_download`,`upload`,`admin_path`,`search_input`,`url_param`,`command_candidate`,`auth_surface` 等 |
| `method_confidence` | low/medium/high |
| `url` / `path` / `url_hash` | 既有 |

- 分组聚合：`GET /projects/:id/api-specs/overview` 返回按 domain_group/method/auth_required/risk_tag 的计数与覆盖（哪些已做匿名探测/角色矩阵/验证）。
- 匿名探测（可选阶段）：对候选 API 的 GET/HEAD 发匿名请求（带登录页/fallback 判定），记录 `auth_required`（200 且非登录/fallback→none；401/403/登录跳转→required；无法判定→unknown），受 Job 预算与速率限制。写方法不主动探测。
- 该资产化结果直接供 `05` 矩阵与 `06` 验证引擎选取候选（风险标签+参数位置）。

---

## 7. 前端交互（联动 `09`）

- 认证面页：“扫描认证面” → 异步 Job 卡片显示进度/阶段/请求数/停止原因；完成后分页显示认证面（页面/API 分列）与 API 清单。
- API 清单页：按域分组折叠、按方法/认证要求/置信度/来源/风险标签筛选；行可展开看参数、证据片段（高亮 JS 位置）、一键建凭证/发 Repeater/加入矩阵/发验证。
- 导入：拖拽 HAR/OpenAPI/Postman/curl 文本或文件；预览将导入条目数/范围外数量/敏感信息脱敏提示；完成后给摘要链接。
- 爬取选项：`mode=static|browser|auto`、`include_js`、预算（页/请求/JS 大小/时长）、身份选择；浏览器模式显示“需启用浏览器爬虫且流量经范围代理”提示。

---

## 8. API 契约摘要

- `POST /projects/:id/auth-surface/crawl`：请求扩展 `mode, budget, identity_role_key, include_sourcemap?`；默认异步；响应 202/job_id。
- `GET /projects/:id/api-specs`（已有）扩展查询 `domain_group, source_kind, risk_tag, min_confidence, has_params`；分页。
- `GET /projects/:id/api-specs/overview`。
- `POST /projects/:id/api-specs/:id/params`（人工修正参数/方法/是否 API）。
- `POST /projects/:id/auth-surface/infer-login`（从 API 清单/JS/exchange 重算认证面 `api_url`，供 `02` 使用）。
- `POST /projects/:id/imports` + `GET /projects/:id/imports` + `GET /imports/:id`。
- `GET /projects/:id/js-candidates`（低置信候选/噪声审查，可选）。

---

## 9. 测试与验收

1. **单测 jsextract**
   - wrapper `(0,X.he)("/mainPage/getConfigInfo")` → high/POST?（方法按上下文），路径正确；
   - 压缩代码片段 `dist/utils/%5D;var a=1` → 拒绝；
   - URL 二次编码/`\/`/`\u002F` 解码；
   - 模板字符串 `/user/${id}/detail` → path 参数；`?a=1&b=2` → query 参数；
   - 静态资源过滤；注释/正则字面量内伪路径不误提。
2. **61.210 集成**：crawl include_js=true（Job 化）完成；API 清单 ≥38 业务路径且无碎片；`app.js`/`chunk-vendors.js` 在 artifact 中；`fallback` 判定正确（`/dist/*.map` 不生成误报 API/finding）；secret 扫描不自动建误报。
3. **导入**：HAR/OpenAPI/Postman/curl 样例各 1；重复导入幂等；范围外条目跳过计数；脱敏；HAR 大响应走 artifact；参数合并/observed 优先级测试。
4. **浏览器模式**（功能开关下）：本地 SPA 测试页触发 XHR，捕获 API；试图访问 scope 外域名被代理拦截并记事件；关闭开关时降级静态成功。
5. **SQLite/PG**：批量 upsert 与查询兼容。
6. **性能**：61.210 app.js 693KB 提取 ≤1s；5MB vendor 流式提取 ≤5s、内存峰值低于 200MB（测量方法见 `13`）。
