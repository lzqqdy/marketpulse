# MarketPulse

MarketPulse 是个人多市场行情看板，提供实时币价、全球股指、美股报价、宏观指标和衍生品数据。可按需启用市场异动、价格告警、资产中心和 AI 行情助手「观澜」。

- 设计文档：[docs/README.md](./docs/README.md)
- 架构 RFC：[docs/RFC-001-architecture.md](./docs/RFC-001-architecture.md)
- API 契约：[docs/RFC-002-api-contract.md](./docs/RFC-002-api-contract.md)
- 数据源：[docs/DATA_SOURCES.md](./docs/DATA_SOURCES.md)
- 模块边界：[docs/MODULES.md](./docs/MODULES.md)

## 仓库结构

```
marketpulse/
├── cmd/marketd/      # Go 后端入口
├── internal/         # 后端实现
├── web/              # Vue 3 前端
├── docs/             # RFC 与设计
├── specs/            # Spec Kit 功能规格
├── deploy/           # 部署模板（含 Docker 说明）
├── Dockerfile        # 多阶段镜像构建
├── docker-compose.yml
└── Makefile          # 构建 / 部署命令（Linux/macOS/Git Bash）
```

## 快速开始

### Linux / macOS / Git Bash

```bash
make help
make setup-config   # 首次：生成 config/config.yaml
make test           # Go 单元测试
make dev-api        # Gin :8080

# 另一个终端
npm --prefix web ci # 首次安装前端依赖
make dev-web        # Vite :5173
```

### Windows（PowerShell）

```powershell
cd F:\lzqqdy\marketpulse

# 推荐：用 .cmd 包装，无需改执行策略
.\scripts\dev.cmd help
.\scripts\dev.cmd setup-config
.\scripts\dev.cmd api            # 终端 1：后端 :8080
.\scripts\dev.cmd web            # 终端 2：前端 :5173
.\scripts\dev.cmd dev            # 同时启动前后端

# 或直接运行 .ps1（需先放开执行策略，见下方说明）
.\scripts\dev.ps1 api
```

```bash
curl -s http://127.0.0.1:8080/healthz
curl -s http://127.0.0.1:8080/api/v1/market/snapshot
```

浏览器打开 `http://localhost:5173`。后端收到 Ctrl+C 或 SIGTERM 后停止接收新连接，通知 WebSocket 客户端断开，最多等待 8 秒让正在处理的请求完成。超时会强制关闭剩余 HTTP 连接并以非零状态退出。

## 当前功能

| 模块 | 说明 |
|------|------|
| 币价表 | Binance WS 实时推送，USDT/¥ 双价 |
| 宏观指标 | 总市值、恐惧贪婪、多空比、资金费率、爆仓等 |
| 全球速览 | 14 个指数/商品（百度主源，腾讯/东财备用）+ 国内金价 |
| 行情中心 | A 股、港股、美股涨跌分布、资金流、热门板块，热力图支持按涨跌幅排序 |
| 美股参考 | 美股及 ETF 报价与 Bitget USDT 合约参考价分栏展示，Binance Alpha 备用 |
| 7×24 快讯 | 百度财经快讯瀑布流 |
| 财经日历 | 中美重点经济数据时间轴，默认展示北京时间今天及前后各七天，上下滑动按周翻页。观澜早晚报选取未来 12 小时最多三组事件 |
| 市场异动 | 聚合加密市场异常信号，提供异动时间线、公开 REST 和 WebSocket 接口（需 `mysql` + `event.enabled`） |
| K 线抽屉 | lightweight-charts，crypto/alpha WS 实时，指数 REST |
| 数据源健康 | Provider 状态面板，30s 轮询 |
| 用户中心 | 登录 / 资料 / 头像 / 改密（需 `mysql` + `redis` + `users.enabled`） |
| 价格告警 | 规则评测 + 站内 / 邮箱 / PushPlus；标的含现货、指数、美股参考 |
| 资产中心 | 持仓/本金、实时总览、日快照、报告图表（需 `mysql` + `users` + `portfolio.enabled`） |
| AI 助手「观澜」 | 多轮对话、SSE 流式回答、工具执行进度、数据来源与时效提示 |
| 观澜日报 | 首页查看早晚报和往期，用户中心按时段订阅站内提醒或微信 PushPlus |
| 系统设置 | 管理员可在用户中心对比配置模板，以表单或 YAML 编辑配置，保存后重启 `marketd` 生效 |

业务模块的开关和依赖见 [配置模板](./config/config.example.yaml)。启用用户中心后，可参考 [admin.txt.example](./admin.txt.example) 在 `marketd` 工作目录的 `admin.txt` 中填写管理员手机号。程序只读取首个非空、非注释行。

### 启用观澜日报

启用 MySQL、Redis 和用户中心后，将 `briefing.enabled` 设为 `true` 并重启。默认只为日报创建 [三张新表](./internal/briefing/schema.sql)。手动执行该 SQL 后可设置 `briefing.auto_migrate` 为 `false`。

每天北京时间 08:00 和 20:00 各生成一份公共日报。重启会补建最近一期，超过 30 分钟不再补推。AI 未启用或摘要生成失败时发布数据版。启用 `event` 和 `portfolio` 可分别提供异动和个人资产信息。

用户默认不订阅。微信复用账户资料中的 PushPlus Token。持仓信息需主动勾选，资产金额需单独授权才能发到微信，更换 Token 后需重新勾选。个人资产不参与公共 AI 摘要。

站内消息优先投递。微信最多并发 4 个请求，明确可重试的失败间隔 1 分钟重试，含首次最多 3 次。超时或中断后无法确认结果的投递标为 `unknown`，不自动重发。

### 启用「观澜」

1. 在 `config/config.yaml` 中配置并启用 MySQL、Redis 和用户中心，确保有可登录的账号。按模型服务配置 `ai.base_url` 和 `ai.model`。
2. 设置 `ai.enabled: true`，在后端进程环境中通过 `MARKETPULSE_AI_API_KEY` 提供密钥。使用 DeepSeek 且 `ai.api_key` 为空时，也可用 `DEEPSEEK_API_KEY`。请勿将密钥提交到仓库。
3. 重启后端，确认 `GET /healthz` 返回的 `ai` 为 `enabled`。登录后点击悬浮按钮，可使用盘面简报、单标复盘和标的对比。

资产体检和异动复盘分别需要启用 `portfolio.enabled` 和 `event.enabled`。助手的工具只读，个人资产查询限定为当前登录用户，无法修改持仓或下单。

## 部署

### Docker（推荐快速体验 / 新环境）

```bash
docker compose up -d --build          # 仅行情（单端口 :8080）
# 或: make docker-up

docker compose --profile db up -d --build   # 行情 + MySQL + Redis
# 或: make docker-up-db
```

详细说明：[docs/RFC-003-deployment.md §1.1](./docs/RFC-003-deployment.md) · [deploy/docker.md](./deploy/docker.md)

### HK VPS（ship）

推荐 **`make ship`**：单端口（默认 `:8080`）对外，源码同步到服务器 Git 仓库目录。

```bash
cp deploy/deploy.local.yaml.example deploy/deploy.local.yaml
# 配置 ssh_host、remote_dir: /home/lzqqdy/github/marketpulse

make ship                 # 构建 + 同步 + 重启
make ship-commit          # 同上，并在服务器 git commit
make ship SHIP_GIT_COMMIT=1   # 单次自动提交
```

- 部署详解：[docs/RFC-003-deployment.md](./docs/RFC-003-deployment.md)
- 模板说明：[deploy/README.md](./deploy/README.md)
- 使用 **Nginx + 域名** 时：`make deploy DEPLOY_HOST=user@host`

## 开发方式

在仓库根目录运行以下检查。前端构建和类型检查需分别执行。

```bash
make test
go vet -buildvcs=false ./...
npm --prefix web test
npm --prefix web run typecheck
npm --prefix web run build
```

### Spec Kit（新功能推荐）

已集成 [GitHub Spec Kit](https://github.com/github/spec-kit)。在 Cursor Agent 中使用 `/speckit-specify` 开始新功能开发。详见 [docs/SPEC_KIT_GUIDE.md](./docs/SPEC_KIT_GUIDE.md)。

### Vibe Coding（增量改造）

- 后端改动：`internal/`、`cmd/`
- 前端改动：`web/src/features/{market,events,auth,alerts,portfolio,ai,admin}/`
- 契约变更：先改 `docs/RFC-002-api-contract.md`
- 路线图：按 `docs/RFC-004-implementation-roadmap.md` 逐步推进
