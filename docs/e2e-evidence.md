# AgentHub v1 E2E 验证证据

本文记录 AgentHub v1 的分层验证证据，对应 [technical-design.md](./technical-design.md) 第 16 节的 11 条验收标准。

## 证据分层

1. **单元测试** — `go test ./...`（领域状态、布局、广播、TUI 逻辑）
2. **并发安全** — `go test -race ./...`
3. **Fake Herdr E2E** — 真实 socket client + 内存 fake server（`internal/e2e`）
4. **真实 Herdr 布局 E2E** — 在授权的 Tab 2（`w1:t5`）单 pane 中启动
5. **真实 Agent 广播 E2E** — 真实 Codex / Claude Code

## 验收标准逐条证据

| # | 标准 | 证据 | 状态 |
|---|---|---|---|
| 1 | 普通终端运行无布局变更并返回明确错误 | `internal/preflight` 单测 `TestRejectsOutsideHerdrWithoutWrites`（HERDR_ENV≠1 时零 client 调用） | ✅ |
| 2 | 多 pane tab 无布局变更并返回明确错误 | `TestRejectsMultiPaneWithoutWrites`（仅 snapshot 调用，无写操作） | ✅ |
| 3 | 单 pane tab 形成上方左右 Agent、下方 TUI 布局 | 真实 E2E：`w1:t5` 从 `[w1:pN]` 变为 `[w1:pV, w1:pW, w1:pN]`（Codex 左、Claude 右、TUI 下），split down → swap → split right | ✅ |
| 4 | Codex 与 Claude 都从启动目录启动 | 真实 E2E：两个 agent pane 的 `cwd` 均为 `/home/kowloonzh/workspace/go/agenthub` | ✅ |
| 5 | Enter 同时提交给两个 Agent | Fake E2E：单条消息并发触发两次 `agent.prompt`；真实 E2E：Codex 与 Claude 均收到哨兵（Claude 实际回复） | ✅ |
| 6 | Shift+Enter 只插入换行不提交 | 真实 E2E：发送 `line1` + Shift+Enter + `line2` → textarea 显示两行，未产生新广播 | ✅ |
| 7 | 连续 A、B 按顺序接收 | 单测 `TestRapidMessagesKeepOrderPerTarget`（FIFO，每目标 A→B） | ✅ |
| 8 | 单侧提交失败不影响另一侧 | 单测 `TestPartialFailurePreservesOtherSide` | ✅ |
| 9 | `/exit` 和 Ctrl+C 都关闭两个 Agent pane | 真实 E2E：Ctrl+C 与 `/exit` 均使 `w1:t5` 恢复到 `[w1:pN]` | ✅ |
| 10 | 退出后 tab 保留、原始 pane 恢复整屏并返回 shell | 真实 E2E：`w1:t5` 保留，`w1:pN` 恢复整屏，shell 提示符返回 | ✅ |
| 11 | 不修改其他 tab/workspace/worktree/配置 | 真实 E2E：全程 `w1:t1`（8 pane）未变，source pane 未关闭 | ✅ |

## 真实 E2E 关键证据（2026-08-14，Tab 2 = `w1:t5`）

- **基线**：`w1:t5` 仅 1 个 pane `w1:pN`（cwd = 本仓库）；`w1:t1` 为 8 pane（未触碰）。
- **布局**：启动 agenthub 后 `w1:t5` = `[Codex pane, Claude pane, w1:pN]`，split down → swap → split right，TUI 在 `w1:pN`。
- **双 Agent 就绪**：Codex 与 Claude 均 `interactive_ready=true`（`ah_<runid>_codex` / `ah_<runid>_claude`）。
- **双 Agent 广播**：通过底部 TUI 输入唯一哨兵 `AGENTHUB_DUAL_E2E_SENTINEL_1786709223` 并按 Enter：
  - Codex 对话中收到该哨兵（composer 与提交消息均可见）。
  - Claude 对话中收到该哨兵，并实际回复“That looks like an automated E2E test sentinel…”。
  - TUI 显示 `Last #1  Codex ✓  Claude ✓`。
- **退出**：`/exit` 后 `w1:t5` 恢复 `[w1:pN]`，`w1:t1` 不变。

## 关键实现要点

1. **connection-per-request**：Herdr 对 request/response 方法每请求新建连接，仅 `events.subscribe` 长连接。
2. **`agent.start` 是异步的**：socket `agent.start` 立即返回 `launch_pending=true`，必须轮询 `agent.get` 直到 `interactive_ready=true`（CLI `herdr agent start` 会客户端侧等待）。
3. **`agent_pane_busy` 是瞬态**：新 split 的 pane 其 shell 尚未就绪时会返回该错误，需短暂重试 `agent.start`。
4. **集成 hook 前置条件**：`agent.prompt` 要求目标为 `interactive_ready` 的 active named agent；该就绪态由 Herdr 的屏幕检测 + 各 agent 的集成 hook（`herdr integration install codex|claude`）上报 session 共同完成。

## 已知环境说明

真实广播需要 Codex/Claude 的 Herdr 集成 hook 已安装（`herdr integration install codex|claude`）。本次 E2E 临时安装后已 `uninstall` 并还原到无 hook 状态（`~/.codex/hooks.json`、`~/.codex/herdr-agent-state.sh`、`~/.claude/hooks/herdr-agent-state.sh` 已移除，`~/.claude/settings.json` 已还原）。

## 复现命令

```bash
go test -race ./...           # 单元 + 并发 + Fake E2E
go vet ./...
go build ./cmd/agenthub
```
