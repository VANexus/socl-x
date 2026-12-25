# socl-x QUANT

极低延迟、高鲁棒性的量化选课 SaaS 平台：

- **Rust 1.100 HFT 执行引擎（`engine/`）**：HTTP `Date` 时钟跳变沿校准（Christian 算法）、`TCP_NODELAY` 长连接预热、零分配预序列化 HTTP/1.1 帧、自旋等待精准开火、自适应投机波次、志愿组内串行替补与组间可控并发、熔断保护。
- **Go 1.27 控制面与 OMS（`cmd/socl-control/`、`internal/`）**：多租户 SaaS 账号（Argon2id + HttpOnly Session + 可选邀请码）、AES-256-GCM 凭据库、SQLite WAL 持久化、教务双模式接入（学号密码+人工验证码 / `JSESSIONID` 导入）、后台心跳保活、中文课表位掩码冲突检测、定时开抢 + 余量捡漏（Order-Book Watch）、本地 Unix Socket 对接 Rust 引擎与 per-user SSE 遥测流。
- **Next.js 16.5.3 量化控制台（`app/`）**：`cacheComponents` + `partialPrefetching` + `@cbr-maw/design-system`，包含 `/login`、`/register`、`/connect`、`/courses`（提前选课与志愿组编排）、`/`（量化执行终端与实时瀑布图）。

## 启动方式

1. 启动 Rust 执行引擎：
```bash
cd engine && cargo build --release
ENGINE_SOCK=/tmp/socl-engine.sock ./engine/target/release/socl-engine
```

2. 启动 Go 1.27 控制面：
```bash
go build -o socl-control ./cmd/socl-control
APP_SECRET_KEY=<你的密钥> ENGINE_SOCK=/tmp/socl-engine.sock ./socl-control
```

3. 启动 Next.js 16.5.3 前端：
```bash
pnpm install
pnpm build && pnpm start
```

## 验证命令

```bash
cd engine && cargo test
go test -race ./...
pnpm typecheck && pnpm build
```

## 边界说明

- 教务验证码必须由用户本人填写，系统不做任何自动破解或绕过。
- 校园网直连：Go 与 Rust 均显式禁用 `HTTP_PROXY` / `HTTPS_PROXY`。
- 离线可用：在 `/courses` 页面点击「导入离线样本」即可加载 `recon/courses-all.csv` 体验完整选课编排与冲突检测流程。
