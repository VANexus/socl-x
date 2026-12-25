# SaaS 选课服务设计

## 目标

每个学生独立登录、独立观察课程、独立创建抢课任务。系统在选课前持续记录课程余量，在任务时间到达后按优先级顺序提交，并保留完整审计记录。

## 组件

- `Next.js 控制台`：登录、验证码、课程观察表、任务编辑、实时状态。
- `Go API`：会话管理、课程查询代理、任务 CRUD、队列调度。
- `SQLite`：用户、加密凭据、会话、课程快照、任务、尝试记录。
- `Worker`：驻留校园网，负责到点提交；与 API 同进程或独立进程运行。
- `Observer`：选课前按固定频率查询课程列表，写入只追加的课程快照。

## 数据模型

### users

- `id`
- `student_no`（唯一）
- `password_ciphertext`（AES-GCM，密钥来自环境变量）
- `session_cookie`
- `session_expires_at`
- `created_at`
- `updated_at`

### course_observations

- `id`
- `user_id`
- `course_code`
- `course_name`
- `teacher`
- `class_id`
- `schedule_json`
- `seats`
- `conflict`
- `observed_at`
- `source_window`

约束：同一用户、同一教学班、同一观察时间只写一次。

### jobs

- `id`
- `user_id`
- `name`
- `fire_at`
- `status`：`draft / armed / running / succeeded / partial / failed / cancelled`
- `created_at`
- `updated_at`

### job_targets

- `id`
- `job_id`
- `priority`
- `group_key`（同一课程只能成功一次）
- `class_id`
- `endpoint`
- `status`：`pending / submitted / skipped / failed`
- `last_error`
- `updated_at`

唯一约束：`(job_id, group_key)`。

### attempts

- `id`
- `job_id`
- `target_id`
- `requested_at`
- `response_code`
- `success`
- `message`
- `latency_ms`

## 队列规则

1. 任务到达 `fire_at` 后，Worker 原子认领，只允许一个执行者。
2. 按 `priority` 顺序执行；同一 `group_key` 成功后跳过后续备选。
3. 只有明确“人数已满”才切换同组备选；登录失效、冲突、网络异常立即停止并告警。
4. 每次尝试先写 `attempts`，再更新 `job_targets`，崩溃后可以恢复。
5. 已完成分组持久化；API、Worker、重启都不能重复提交已完成分组。
6.  fire 前重新验证会话、时钟和课程余量；会话失效时不提交。

## 观察与抢课

- Observer 在选课前记录每门课程的余量、冲突、时间和教学班 ID。
- 任务可以使用最新快照重新排序，但不得在未确认的情况下替换用户指定的教学班。
- 到点提交使用校园网直连、长连接、连接池和禁用代理的 HTTP Transport。
- 控制台展示预计延迟、会话有效期、最近观察时间、队列进度和每次尝试结果。

## 登录与安全

- 用户输入学号和密码；验证码由教务系统生成，控制台展示图片，由用户填写。
- 密码只以 AES-GCM 密文落库；日志、API 响应、前端状态都不返回明文。
- Session cookie 按用户隔离，设置过期时间并定期验证。
- 所有任务操作校验用户归属；管理接口单独鉴权。
- 验证码、Cookie、密码和授权头不进入日志。

## 稳定性

- 启动时检查数据库迁移、时区、系统时钟和校园网路由。
- Worker 使用单飞锁防止重复调度。
- 优雅停机时停止认领新任务，等待当前 HTTP 请求结束。
- 状态文件或数据库提交失败时停止后续提交，避免不确定性扩散。
- 控制台轮询失败只显示错误，不影响 Worker。

## 实施顺序

1. 将当前单用户队列抽象成 `users / jobs / job_targets / attempts`。
2. 增加 SQLite 迁移和加密凭据存储。
3. 增加验证码登录流程与 Session 生命周期。
4. 增加 Observer 和课程快照查询 API。
5. 增加多用户任务归属校验与限流。
6. 增加真实环境回归：登录、观察、退课、单门提交、满员备选、会话过期、重启幂等。
