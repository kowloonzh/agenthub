# AgentHub

[English](README.en.md)

AgentHub 是一个单二进制 TUI，用于把同一条文本消息同时广播给两个运行在
[Herdr](https://github.com/openai/herdr) pane 中的编码 Agent（Codex 与
Claude Code）。

![AgentHub 同时向 Codex 和 Claude Code 广播消息](docs/images/agenthub-screenshot.png)

启动后它在当前 Herdr tab 的唯一 pane 内运行，把该 pane 变成底部输入区，并在上方
创建左右两个 pane 分别运行 Codex 和 Claude Code：

```text
┌────────────────────────┬────────────────────────┐
│ Codex                  │ Claude Code            │
├────────────────────────┴────────────────────────┤
│ AgentHub TUI                                    │
│ > 输入消息                                      │
└─────────────────────────────────────────────────┘
```

## 安装

### 二进制安装（推荐）

从 [GitHub Releases](https://github.com/kowloonzh/agenthub/releases) 下载对应
系统与 CPU 架构的压缩包，例如：

```text
agenthub_v1.0.0_darwin_amd64.tar.gz
agenthub_v1.0.0_darwin_arm64.tar.gz
agenthub_v1.0.0_linux_amd64.tar.gz
agenthub_v1.0.0_linux_arm64.tar.gz
agenthub_v1.0.0_windows_amd64.tar.gz
agenthub_v1.0.0_windows_arm64.tar.gz
```

Linux amd64 示例：

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v1.0.0/agenthub_v1.0.0_linux_amd64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v1.0.0_linux_amd64/agenthub /usr/local/bin/agenthub
```

macOS Apple Silicon 示例：

```bash
curl -L -o agenthub.tar.gz \
  https://github.com/kowloonzh/agenthub/releases/download/v1.0.0/agenthub_v1.0.0_darwin_arm64.tar.gz

tar -xzf agenthub.tar.gz
sudo install -m 0755 agenthub_v1.0.0_darwin_arm64/agenthub /usr/local/bin/agenthub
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

发布到 GitHub 后也可直接安装最新版：

```bash
go install github.com/kowloonzh/agenthub/cmd/agenthub@latest
```

或复制到系统目录：

```bash
sudo install -m 0755 agenthub /usr/local/bin/agenthub
```

## 前置条件

- Linux / macOS（v1 以 Unix 平台为目标）
- 已安装并登录 Codex CLI 与 Claude Code CLI
- 已运行 Herdr（AgentHub 使用 `HERDR_SOCKET_PATH` 指向的 socket）
- 在当前 Herdr tab 中恰好只有一个 pane 时启动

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
2. 在该 pane 的 shell 中运行 `agenthub`。
3. 启动后底部为输入区，上方两个 pane 分别启动 Codex 与 Claude Code。

启动约束：必须满足 `HERDR_ENV=1`、`HERDR_SOCKET_PATH` 非空、`HERDR_WORKSPACE_ID`/
`HERDR_TAB_ID`/`HERDR_PANE_ID` 非空，且当前 tab 恰好只有一个 pane 且其 ID 等于
`HERDR_PANE_ID`。不满足时 AgentHub 直接报错退出，不会修改布局。

## 按键

| 输入 | 行为 |
|---|---|
| Enter | 广播当前文本给 Codex 与 Claude Code |
| Shift+Enter | 在输入框中插入换行 |
| Ctrl+C | 与 `/exit` 相同，退出并清理 |
| `/exit` 后 Enter | 退出并清理（不广播） |

- 纯空白输入不发送。
- `/exit anything` 会作为普通消息广播（仅 `strings.TrimSpace(text) == "/exit"` 触发退出）。
- 输入历史只保存在内存，不落盘。

## 退出语义

`/exit` 与 Ctrl+C 会：停止接受新广播 → 关闭 Claude pane → 关闭 Codex pane →
AgentHub TUI 退出 → 原始 pane 恢复整屏 → 回到 shell。当前 tab 始终保留，AgentHub
不会关闭它。

## 广播语义

- 单条消息并发提交给两个 Agent，只等待 Herdr 对 `agent.prompt` 的提交响应，不等待
  Agent 回答完成。
- 多条消息按 FIFO 顺序处理；一边提交失败不影响另一边，不自动重试。

## 边界与限制

v1 不包含：

- 从普通终端自动启动 Herdr
- 任意数量 Agent（固定 Codex + Claude Code）
- 用户配置文件
- 图片 / 附件 / 文件上传
- 聚合或复制 Agent 回答
- 自动创建 Git worktree 或解析 `AGENTS.md`

AgentHub 不替 Agent 管理 worktree，也不解释 `AGENTS.md`；两个 Agent 从启动目录
启动，之后由 Agent 自己依据项目规则工作。

## 常见错误

启动失败时，agenthub 会先打印原因与修复步骤，再输出一段「给 AI 的诊断提示词」
（含当前环境探测结果），把它原样复制给 Codex / Claude Code / 任意 AI 助手即可
获得逐步排查方案。

- `agenthub must run inside a single-pane Herdr tab.` — 当前 tab 不止一个 pane，
  请新建一个空 tab 再运行。
- `HERDR_SOCKET_PATH is empty` — 不在 Herdr pane 内，或环境变量未注入。
- `connect to herdr: ...` — Herdr 未运行或 socket 路径不可达。
- `agent_pane_busy: ... not an available shell` — 新建 pane 的 shell 尚未就绪，
  重试即可。

## 验证

```bash
go test -race ./...
go vet ./...
go build ./cmd/agenthub
```

分层验证证据见 [docs/e2e-evidence.md](docs/e2e-evidence.md)。

## 文档

- 技术方案：[docs/technical-design.md](docs/technical-design.md)
- 实施方案：[docs/implementation-plan.md](docs/implementation-plan.md)
