# AgentHub

[English](README.en.md)

AgentHub 是一个单二进制 TUI，用于把同一条文本消息同时广播给多个运行在
[Herdr](https://github.com/openai/herdr) pane 中的编码 Agent。v2 在配置文件中定义
1～8 个候选 Agent（Codex、Claude Code、pi 等），运行期通过第一行的常驻鼠标卡片
启用或关闭任意 Agent，同时活动最多 4 个，无需重启、无需键盘快捷键。

![AgentHub v2 在真实 Herdr 与 Ghostty 中运行](docs/images/agenthub-v2-ghostty.png)

启动后它在当前 Herdr tab 的唯一 pane 内运行，把该 pane 变成底部输入区（控制栏 +
紧凑 Composer），并在上方按规范 BSP 平铺 1～4 个 Agent pane：

```text
┌──────────────────────┬──────────────────────┐
│  A                   │  B                   │
├──────────────────────┤                      │
│  C                   │                      │  ← 2/3/4 Agent 平铺
├──────────────────────┴──────────────────────┤
│ AgentHub [✓ Codex ●] [□ pi]                 │  ← 常驻鼠标控制栏
│ › 输入消息                                   │
└─────────────────────────────────────────────┘
```

## 安装

### 二进制安装（推荐）

从 [GitHub Releases](https://github.com/kowloonzh/agenthub/releases) 下载对应
系统与 CPU 架构的压缩包，例如：

```text
agenthub_v2.0.0_darwin_amd64.tar.gz
agenthub_v2.0.0_darwin_arm64.tar.gz
agenthub_v2.0.0_linux_amd64.tar.gz
agenthub_v2.0.0_linux_arm64.tar.gz
```

Linux amd64 示例：

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v2.0.0/agenthub_v2.0.0_linux_amd64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v2.0.0_linux_amd64/agenthub /usr/local/bin/agenthub
```

每次 Release 均附带 `checksums.txt`，可用于 SHA256 校验。

### 源码安装

需要 Go 1.26+：

```bash
git clone https://github.com/kowloonzh/agenthub.git
cd agenthub

go test ./...
go build -o agenthub ./cmd/agenthub
```

安装到 `~/go/bin`（确保该目录在 `PATH` 中）：

```bash
go install ./cmd/agenthub
```

## 前置条件

- Linux / macOS（以 Unix 平台为目标）
- 已安装并登录你配置的 Agent CLI（默认 Codex CLI 与 Claude Code CLI）
- 已运行 Herdr（AgentHub 使用 `HERDR_SOCKET_PATH` 指向的 socket）
- 在当前 Herdr tab 中恰好只有一个 pane 时启动

## 配置

未指定 `--config` 时自动读取 `$HOME/.agenthub/config.toml`；文件不存在时使用
内置默认配置（Codex + Claude Code）。显式 `--config` 始终优先。

`--config <path>` 指定的文件不存在时直接报错；自动发现到的文件解析或校验失败时
也直接报错，绝不静默回退到默认配置。配置文件为 TOML，schema `version = 1`：

如果交给 AI Agent 配置，直接让它运行 `agenthub --help`：帮助末尾包含“给 AI
Agent 的配置提示词”，说明询问项、默认路径、TOML 规则、安全边界和校验命令。

```toml
version = 1

# 可选；1～4 个不同 ID。不填写时：单个定义启动它自己，两个及以上默认启动前两个。
initial_agents = ["codex", "claude"]

startup_timeout = "45s"
prompt_timeout = "30s"

[[agents]]
id = "codex"
label = "Codex"
kind = "codex"
args = []

[[agents]]
id = "claude"
label = "Claude"
kind = "claude"
args = []

[[agents]]
id = "codex-deepseek"
label = "codex-deepseek"
kind = "codex"
args = ["--profile", "deepseek"]

[[agents]]
id = "pi"
label = "pi"
kind = "pi"
args = []
```

要点：

- 1～8 个 `[[agents]]` 候选定义，ID 唯一；0 个或 9 个会在连接 Herdr 之前被拒绝。
- `initial_agents` 和运行期 active set 仍限制为 1～4 个。
- 运行期只会启动**当前激活**的 Agent；未激活的定义（如 codex-deepseek、pi）不会
  预启动，需要时点击卡片即时启动。运行期的启用/关闭不会写回配置文件。
- `args` 作为字符串数组原样传给 `agent.start`：不经 shell、不展开 `$HOME`/`~`、
  不解析引号、管道、`&&` 或通配符。因此不要把 token、密码等敏感值写进 args。
- 未知字段、非法/重复 ID、非法 duration、`initial_agents` 引用不存在的 ID 都会在
  连接 Herdr 之前报错。
- 用以下命令校验配置（不连接 Herdr、不修改布局）：

```bash
agenthub --config ./testdata/example-config.toml --check-config
# 输出：config source / agents 数量 / initial_agents（按 Catalog 顺序）
```

## 构建

```bash
go build -o ./bin/agenthub ./cmd/agenthub
```

注入版本号：

```bash
go build -ldflags "-X main.version=$(git describe --tags --always 2>/dev/null || echo dev)" -o ./bin/agenthub ./cmd/agenthub
```

## 运行

1. 在 Herdr 中新建一个空 tab（或确认当前 tab 只有一个 pane）。
2. 在该 pane 的 shell 中运行 `agenthub`（可加 `--config <path>`）。
3. 启动后底部为输入区，上方按配置的 `initial_agents` 平铺初始 Agent（默认前两个）。

启动约束：必须满足 `HERDR_ENV=1`、`HERDR_SOCKET_PATH` 非空、`HERDR_WORKSPACE_ID`/
`HERDR_TAB_ID`/`HERDR_PANE_ID` 非空，且当前 tab 恰好只有一个 pane 且其 ID 等于
`HERDR_PANE_ID`。不满足时 AgentHub 直接报错退出，不会修改布局。

## 鼠标卡片控制栏

第一行是常驻 Agent 控制栏，始终显示**全部**配置的 Agent：

```text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]
```

- `✓` 表示该 Agent 当前活动，`□` 表示未活动；彩色圆点表示 Herdr 状态
  （idle/working/blocked/done 等），不显示常驻状态文字。
- **点击整张卡片**切换：点未活动卡片启用，点活动卡片关闭。鼠标是唯一的 Agent
  变更入口，没有方向键 / Space / 功能键快捷键——方向键、Space 和普通字符始终
  用于在 Composer 中编辑文本。
- 点击未活动卡片后立即显示 `✓` 和黄色状态点，表示启动请求已经受理；Agent
  ready 后状态点变绿。启动失败则恢复 `□` 并在 footer 显示原因。pending 期间
  的重复点击会被忽略。
- 关闭 working/blocked 的 Agent 需要**连续点击两次**：第一次点击卡片后 footer
  提示「再次点击」确认，3 秒内第二次点击才真正关闭；不会弹出 modal。
- 最后一个活动 Agent 不可关闭，点击会被拒绝并显示提示。
- 点击卡片不会改变 Composer 里的内容、光标位置或键盘焦点。
- AgentHub 使用 Alt Screen 渲染：从 source pane 的 (0,0) 开始绘制，卡片行
  固定为局部坐标 Y==0，鼠标消息坐标即屏幕可见坐标，不再受历史输出行偏移影响。

## 按键

| 输入 | 行为 |
|---|---|
| Enter | 广播当前文本给当前全部活动 Agent |
| Shift+Enter | 在输入框中插入换行 |
| Ctrl+C | 与 `/exit` 相同，退出并清理 |
| `/exit` 后 Enter | 退出并清理（不广播） |

- 纯空白输入不发送。
- `/exit anything` 以及未知 `/xxx` 都会作为普通消息广播（仅
  `strings.TrimSpace(text) == "/exit"` 触发本地退出）。`/agents` 与普通消息
  一样被广播，不再打开任何面板。
- 输入历史只保存在内存，不落盘。

## 底部 TUI 与 Composer

底部 source pane 的布局 rect 目标高度约 7 行，固定包含控制栏、Composer 和 footer；
Herdr 分隔线会使实际 PTY 视口少 2 行：

- Composer 采用紧凑 Codex 风格：无边框、整块背景色铺满 pane 宽度。
- 空输入的内容区为 1 行，块内默认保留上下各 1 行同色留白；输入增加（含窄
  窗口自动折行）时内容区最多 3 行，超出后内部滚动。
- 在 5 行实际视口中，内容增长时先去掉底部、再去掉顶部留白，始终保留控制栏、
  输入内容和 footer；padding 使用 renderer-safe 普通空格，真实 ANSI 背景不会
  被终端擦除优化吞掉。
- `›` 提示符只出现在第一条视觉行，续行用等宽空白对齐。
- 输入、状态变化或广播结果都不会把控制栏挤出第一行。

## 动态布局

活动 Agent 按 Catalog 顺序记为 A、B、C、D，Agent pane 区域始终平铺为规范形状：

```text
1 个                  2 个

┌───────────┐         ┌─────┬─────┐
│     A     │         │  A  │  B  │
└───────────┘         └─────┴─────┘

3 个                  4 个

┌───────┬───┐         ┌─────┬─────┐
│   A   │ B │         │  A  │  B  │
├───────┤   │         ├─────┼─────┤
│   C   │   │         │  C  │  D  │
└───────┴───┘         └─────┴─────┘
```

布局变更只使用 `pane.split` / `pane.swap` / `pane.close` / `layout.set_split_ratio`
等保留运行进程的原语，**绝不使用 `layout.apply`**（它会创建替换 tab 并丢失 live
PTY 与滚动缓冲）。因此增减任意 Agent 时，其他仍活动的 Agent 会话不会被重启。

## 退出语义

`/exit` 与 Ctrl+C 会：停止接受新广播 → 关闭本次运行创建的所有 Agent pane（含
未提交的候选 pane）→ AgentHub TUI 退出 → 原始 pane 恢复整屏 → 回到 shell。
当前 tab 始终保留，AgentHub 不会关闭它，也不会关闭其他 tab/workspace 中的任何
pane。

## 广播语义

- 单条消息并发提交给当前全部活动 Agent，只等待 Herdr 对 `agent.prompt` 的提交
  响应，不等待 Agent 回答完成。
- 多条消息按 FIFO 顺序处理；一边提交失败不影响另一边，不自动重试。
- 每个广播批次使用提交时刻的**不可变目标快照**。启用/关闭 Agent 期间暂停接受
  新广播，已接受的广播按原目标完成；新目标组合只在事务成功后才生效，同一条
  消息绝不会发给新旧混合的目标集。
- 启用失败（split/start/ready 等）会关闭候选 pane 并保留旧活动集合与旧广播目标；
  关闭失败保留目标 Agent；关闭成功但后续布局规范化失败时，已关闭的实例会立即
  从广播目标移除，并进入 degraded 状态提示。

## 边界与限制

AgentHub v2 不包含：

- 从普通终端自动启动 Herdr
- 同时运行 5 个以上 Agent pane（配置数量再多也不会全部启动）
- 任意可执行文件（`command = "/path/to/custom-agent"` 不支持；只支持 Herdr 的
  `kind` + 启动参数）
- Agent 参数的 shell 解析、变量替换或通配符展开
- 图片 / 附件 / 文件上传
- 聚合或复制 Agent 回答
- 会话挂起、恢复或跨切换的对话历史迁移
- 热重载配置文件或保存 TUI 当前选择到配置文件

AgentHub 不替 Agent 管理 worktree，也不解释 `AGENTS.md`；Agent 从启动目录启动，
之后由 Agent 自己依据项目规则工作。关闭一个 Agent 会终止它的当前会话。

## 常见错误

启动失败时，agenthub 会先打印原因与修复步骤，再输出一段「给 AI 的诊断提示词」
（含当前环境探测结果），把它原样复制给 Codex / Claude Code / 任意 AI 助手即可
获得逐步排查方案。

- `agenthub must run inside a single-pane Herdr tab.` — 当前 tab 不止一个 pane，
  请新建一个空 tab 再运行。
- `invalid config <path>: ...` — 配置文件解析或校验失败（错误含字段位置），
  修正后重试。
- `HERDR_SOCKET_PATH is empty` — 不在 Herdr pane 内，或环境变量未注入。
- `connect to herdr: ...` — Herdr 未运行或 socket 路径不可达。
- `agent_pane_busy: ... not an available shell` — 新建 pane 的 shell 尚未就绪，
  重试即可。

## 验证

```bash
go test -race ./...
go vet ./...
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --version
./bin/agenthub --config ./testdata/example-config.toml --check-config
python3 scripts/e2e-real.py --tab <隔离单 pane tab>   # 真实 Herdr E2E
```

分层验证证据见 [docs/e2e-evidence.md](docs/e2e-evidence.md)。

## 文档

- v2 技术方案：[docs/technical-design-v2.md](docs/technical-design-v2.md)
- v2 实施方案：[docs/implementation-plan-v2.md](docs/implementation-plan-v2.md)
- v1 技术方案：[docs/technical-design.md](docs/technical-design.md)
- v1 实施方案：[docs/implementation-plan.md](docs/implementation-plan.md)
