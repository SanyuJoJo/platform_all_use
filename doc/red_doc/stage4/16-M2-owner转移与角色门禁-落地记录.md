# 16 M2 项目成员：owner 转移与角色门禁

> 定位：在 `15` 的 enforce 覆盖之上，补齐 owner 转移、成员状态展示和项目详情的角色级按钮门禁。
> 状态：2026-12-10 已实现；后端测试、前端类型检查通过。

---

## 1. 交付

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| owner 转移接口 | ✅ | `POST /projects/:id/members/transfer-owner` |
| owner 单例语义 | ✅ | 新 owner 提升；其余 owner 降为 admin；项目 `owner` 字段同步 |
| 转移权限 | ✅ | 当前 owner 或平台超管；admin 不能转移 |
| 转移校验 | ✅ | 目标用户存在且启用；转移写审计 |
| 成员状态展示 | ✅ | 成员列表返回 `user_nickname/user_status`，禁用用户标红 |
| 项目角色信息 | ✅ | `GET /projects/:id` 返回 `member_role/can_write/can_manage/can_transfer_owner` |
| 前端门禁 | ✅ | 项目详情按角色隐藏发起扫描/快照/成员管理/转移 owner |
| 最后 owner 保护 | ✅ | 不能移除/降级最后一个 owner（`14` 已有） |

---

## 2. owner 转移

```text
POST /pentest/projects/:id/members/transfer-owner
{ "username": "bob" }
```

规则：

- 只有当前项目 owner 或平台超管可操作；
- 目标用户必须存在且启用；
- 事务内：
  1. 新 owner 写入/提升为 `owner`；
  2. 其余 `owner` 成员降为 `admin`；
  3. `pentest_project.owner` 更新为新 owner；
- 审计动作：`project.owner.transfer`，记录 `new_owner`；
- 同 owner 重复提交直接返回当前项目，不重复写。

---

## 3. 成员状态

`GET /projects/:id/members` 现在附带：

```json
{
  "username": "alice",
  "role": "owner",
  "user_nickname": "Alice",
  "user_status": 1
}
```

- `user_status=0` 表示账号已禁用；
- 前端成员表显示昵称 + 用户名；禁用用户显示“已禁用”标签；
- 禁用用户不能再被添加为成员，也不能成为新 owner；
- 禁用 owner 不会自动转移，需由 owner/超管手动处理（符合 `03` 的开放问题建议）。

---

## 4. 项目详情角色门禁

`GET /projects/:id` 追加：

```json
{
  "project_member_mode": "enforce",
  "member_role": "viewer",
  "can_write": false,
  "can_manage": false,
  "can_transfer_owner": false
}
```

- `off/shadow` 模式：`can_write/can_manage` 为 true，保持现有平台 RBAC 行为；
- `enforce` 模式：按项目角色计算；
- 前端据此隐藏：
  - 发起扫描（member+）
  - 生成快照（admin+）
  - 添加/改角色/移除成员（admin+）
  - 转移 owner（owner/超管）
- 后端仍会再次校验，前端隐藏不是安全边界。

---

## 5. 验证

```text
cd backend-go
go test ./internal/pentest/ ./internal/migrate/ ./internal/modules/menu/ ./internal/modules/route_perm/ ./internal/modules/auth/ -count=1
# 全部 ok

cd frontend
npx vue-tsc --noEmit   # 通过
npx vite build         # ✓ built in 44.80s
```

新增/覆盖：

- `TestProjectMemberRolesAndScope` 增加 owner 转移：
  - 非 owner 转移失败；
  - owner 转移成功；
  - 旧 owner 降为 admin；
  - 新 owner 为 owner；
- 既有 guard/列表过滤/最后 owner 用例不回归。

---

## 6. 未完成

- Relay Agent / MCP Token 的 `viewer/member/admin` 细粒度 scope 映射（当前 Token 绑定 project，scope 独立）；
- 前端发现/run/风险/Inbox 按钮门禁已由 `17-M2-角色下发与按钮门禁-落地记录.md` 补齐；报告/资产/入口页仍待补；
- owner 禁用后的待办提醒与批量转交；
- 灰度观察看板、拒绝率统计与回滚演练。

---

## 7. 回滚

- 转移接口：撤 `transfer-owner` 路由与前端按钮；不改表结构；
- 角色门禁：前端忽略 `can_*` 字段即回到平台 RBAC 展示；
- 数据：owner 字段与成员角色保留；如需回退由平台管理员手工调整。
