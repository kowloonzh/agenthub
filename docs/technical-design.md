# AgentHub v1 技术方案

## 1. 文档状态

- 状态：已确认，作为 v1 实现基线
- 项目目录：`/home/kowloonzh/workspace/go/agenthub`
- 实现语言：Go
- 目标形态：单二进制 TUI
- Herdr 基线：本方案按 Herdr 0.8.0、Socket Protocol 19 的能力设计
- 配套计划：[AgentHub v1 实施方案](./implementation-plan.md)

## 2. 产品目标

AgentHub 用于把同一条文本消息同时发送给两个位于 Herdr pane 中的编码 Agent。v1 固定支持：

- Codex
- Claude Code（Herdr kind 为 `claude`）

用户在当前 Herdr tab 的唯一 pane 中启动 `agenthub`。AgentHub 将当前 pane 变成底部输入区，并在上方创建左右两个 pane，分别运行 Codex 和 Claude Code。

最终布局：

```text
┌────────────────────────┬────────────────────────┐
│ Codex                  │ Claude Code            │
├────────────────────────┴────────────────────────┤
│ AgentHub TUI                                    │
│ > 输入消息                                      │
└─────────────────────────────────────────────────┘
```

## 3. v1 范围

### 3.1 包含

- 单个 Go 二进制 `agenthub`
- 仅在 Herdr 管理的 pane 内运行
- 要求当前 tab 恰好只有一个 pane
- 固定启动 Codex 和 Claude Code
- 使用启动时的绝对工作目录作为两个 Agent 的初始 cwd
- 文本广播
- Enter 发送
- Shift+Enter 换行
- `/exit` 退出
- Ctrl+C 与 `/exit` 语义一致
- 显示两个 Agent 的状态和最近一次广播结果
- 退出或启动失败时关闭 AgentHub 创建的两个 pane

### 3.2 不包含

- 从普通终端自动启动 Herdr
- 自动创建 workspace 或 tab
- 关闭用户当前 tab
- 任意数量 Agent
- 用户配置文件
- 图片、附件和文件上传
- 聚合或复制 Agent 回答
- Agent 回答完成屏障
- 自动创建 Git worktree
- 自动解析或执行 `AGENTS.md`
- Agent 崩溃后的自动重启
- Herdr Server 断线后的会话恢复
- Windows Named Pipe 支持

v1 以 Unix 平台为目标，Linux 为首要验收环境；macOS 复用 Unix Domain Socket 和信号模型。

## 4. 已确认的行为约束

### 4.1 启动前提

必须同时满足：

1. `HERDR_ENV=1`
2. `HERDR_SOCKET_PATH` 非空
3. `HERDR_WORKSPACE_ID`、`HERDR_TAB_ID`、`HERDR_PANE_ID` 非空
4. 当前 Herdr tab 恰好只有一个 pane
5. 唯一 pane 的 ID 等于 `HERDR_PANE_ID`

不满足时不得修改布局，直接退出并输出可操作错误，例如：

```text
agenthub must run inside a single-pane Herdr tab.
Create a new tab and try again.
```

这里的“唯一 pane”只限定当前 tab；同一 workspace 或 session 中可以存在其他 tab 和 pane。

### 4.2 工作目录

- 启动时读取并绝对化当前 `$PWD`
- 新建的两个 pane 都使用该目录
- AgentHub 不替 Agent 选择 worktree
- Agent 是否创建或切换 worktree，由 Agent 自己依据 workspace 下的 `AGENTS.md` 决定

### 4.3 广播语义

- 每一条用户消息都发送给 Codex 和 Claude Code
- 不检查 Agent 是否 idle
- 不等待 Agent 回答完成
- 只等待 Herdr 对 `agent.prompt` 请求的提交响应
- 同一条广播中的两个 prompt 并发提交
- 多条广播按 FIFO 顺序处理，避免消息顺序颠倒
- 一边成功、一边失败时保留成功结果，不回滚、不自动重试

“发送成功”只表示 Herdr 接受了 prompt，不表示 Agent 已消费或完成回答。

## 5. 总体架构

v1 是一个进程，不再包含外部 controller 或 TUI 子进程。

```text
┌──────────────────────── agenthub 进程 ────────────────────────┐
│                                                               │
│  Bubble Tea event loop                                        │
│      │                                                        │
│      ├── TUI model / textarea / status                        │
│      ├── Broadcast FIFO                                       │
│      └── Lifecycle coordinator                                │
│                │                                              │
│                ▼                                              │
│        Herdr Socket API client                                 │
│        ├── request connection                                  │
│        └── event subscription connection                       │
│                                                               │
└───────────────────────────────────────────────────────────────┘
```

选择直接使用 Herdr Socket API，而不是为每条消息启动 `herdr` CLI 子进程，原因如下：

- 避免把用户 prompt 放入进程参数
- 支持长连接和事件订阅
- 减少频繁创建进程的开销
- 可以明确关联请求 ID 与响应
- 可以使用明确 pane ID，避免依赖 UI 焦点

CLI 仅用于人工诊断，不作为运行期主链路。

## 6. Herdr 集成设计

### 6.1 传输

- Unix Domain Socket 路径来自 `HERDR_SOCKET_PATH`
- 协议为 JSON Lines，一行一个请求或响应
- 请求使用单调递增或 UUID request ID
- JSON 解码忽略未知字段，兼容 Herdr 的向后兼容扩展
- 单条消息设置上限，建议 1 MiB，避免无界内存分配

使用两条连接：

1. request connection：普通请求/响应
2. subscription connection：`events.subscribe` 长连接

这样可以简化事件流和普通响应的并发分发。

### 6.2 启动兼容性检查

连接后先请求 `session.snapshot`，检查：

- server version
- protocol version
- 当前 workspace/tab/pane 是否与环境变量一致
- 当前 tab 的布局是否只有一个 pane

v1 对已验证基线采用能力检查：若 `pane.split`、`pane.swap`、`agent.start`、`agent.prompt` 或 `pane.close` 返回 `unknown_method`，应提示 Herdr 版本不兼容，而不是继续运行。

### 6.3 只使用权威 ID

所有新 pane ID 都从 Herdr 响应中读取，不根据顺序、标签或示例推断。

运行期保存：

```text
sourcePaneID
codexPaneID
claudePaneID
codexAgentName
claudeAgentName
```

清理只能操作 `codexPaneID` 和 `claudePaneID`。

## 7. 布局算法

启动时原始唯一 pane 记为 `P0`，其中正在运行 AgentHub。

### 7.1 创建步骤

1. 对 `P0` 执行 `pane.split(direction=down, focus=false)`，得到新 shell pane `P1`
2. 对 `P0` 和 `P1` 执行 `pane.swap`
3. 此时 `P0` 位于底部，仍运行 AgentHub；`P1` 位于顶部
4. 对 `P1` 执行 `pane.split(direction=right, ratio=0.5, focus=false)`，得到 `P2`
5. 在 `P1` 启动 Codex
6. 在 `P2` 启动 Claude Code

```text
初始             split down          swap              split right

┌──────┐          ┌──────┐            ┌──────┐          ┌───┬───┐
│ P0   │          │ P0   │            │ P1   │          │P1 │P2 │
│ Hub  │    →     ├──────┤      →     ├──────┤    →     ├───┴───┤
│      │          │ P1   │            │ P0   │          │  P0   │
└──────┘          └──────┘            └──────┘          └───────┘
```

### 7.2 高度比例

第一次向下分割的 ratio 根据当前 tab 高度计算：

- 底部目标高度：7～12 行
- 顶部比例限制：0.65～0.85
- 顶部左右比例固定为 0.5

窗口变化由 Herdr 调整 pane，Bubble Tea 接收 resize 事件后重新计算内部 TUI。

### 7.3 焦点

- 所有 split 使用 `focus=false`
- `P0` 在 split 后保持焦点
- swap 后焦点随 `P0` 移到底部
- 如响应显示焦点不是 `P0`，使用明确 pane ID 和方向操作把焦点恢复到底部

## 8. Agent 生命周期

### 8.1 唯一名称

Agent 名称满足 Herdr 命名约束并避免与其他 tab 中的 Agent 冲突：

```text
ah_<runid>_codex
ah_<runid>_claude
```

`runid` 使用短随机十六进制串，整体长度不超过 32。

### 8.2 启动

并发发送：

```text
agent.start(name=<codex-name>, kind=codex, pane_id=P1)
agent.start(name=<claude-name>, kind=claude, pane_id=P2)
```

- 默认启动超时 30 秒
- 两边都成功后，TUI 状态从 `starting` 进入 `ready`
- 启动期间输入框不可发送
- 任意一边失败，执行完整回滚

### 8.3 运行期事件

订阅：

- `pane.agent_status_changed`
- `pane.agent_detected`
- `pane.exited`
- `pane.closed`

状态仅用于显示，不阻止广播。

Agent 意外退出时：

- 标记为 unavailable
- 不自动重启
- 后续广播仍尝试发送给另一边
- 对退出的一边返回明确失败

## 9. 广播队列

### 9.1 顺序模型

使用一个全局 FIFO channel。每个队列项包含：

```text
sequence
text
submittedAt
```

处理一项时并发向两个 Agent 发送 `agent.prompt`，收到两边提交结果后再处理下一项。

这保证：

- 单条消息向两个目标近似同时发送
- 用户快速连续发送 A、B 时，两个 Agent 都先收到 A，再收到 B
- 不需要等待 Agent 回答结束

### 9.2 失败策略

- 不做跨 Agent 事务
- 不自动重试
- 不撤销成功的一边
- TUI 显示每个 Agent 的提交结果

示例：

```text
Last #12  Codex ✓  Claude ✗ agent_prompt_stalled
```

## 10. TUI 设计

建议依赖：

- `charm.land/bubbletea/v2`
- `charm.land/bubbles/v2/textarea`
- `charm.land/lipgloss/v2`

### 10.1 视图

```text
AgentHub  Codex ● working  Claude ● idle
────────────────────────────────────────
> 帮我分析当前项目的认证逻辑_
────────────────────────────────────────
Enter 发送  Shift+Enter 换行  /exit 退出
Last #12  Codex ✓  Claude ✓
```

小尺寸时优先保留输入区和错误信息，压缩帮助行与状态文案。

### 10.2 按键

| 输入 | 行为 |
|---|---|
| Enter | 提交当前文本 |
| Shift+Enter | 在 textarea 中插入换行 |
| Ctrl+C | 执行退出流程 |
| `/exit` 后 Enter | 执行退出流程，不广播 |

终端必须能够区分 Enter 与 Shift+Enter。若收到的键序列不可区分，TUI 应在状态栏提示当前终端不支持 Shift+Enter，而不能把普通 Enter误判为换行。

### 10.3 文本规则

- 纯空白文本不发送
- `strings.TrimSpace(text) == "/exit"` 时退出
- `/exit anything` 作为普通消息广播
- 发送后清空 textarea
- 输入历史只保存在内存，不落盘
- 日志中禁止记录 prompt 正文

## 11. 状态机

```text
preflight
   │
   ▼
layout_creating ─────失败─────► rolling_back ─► exited(error)
   │
   ▼
agents_starting ─────失败─────► rolling_back ─► exited(error)
   │
   ▼
ready ◄──────────────► broadcasting
   │                       │
   └──── /exit/Ctrl+C ─────┘
               │
               ▼
            closing
               │
               ▼
             exited
```

状态变化必须串行化，清理函数必须幂等。

## 12. 退出与回滚

### 12.1 正常退出

1. 停止接受新广播
2. 取消尚未开始的队列项
3. 对已经发出的 prompt 不做撤销
4. 关闭 `P2`（Claude pane）
5. 关闭 `P1`（Codex pane）
6. `P0` 自动扩展为当前 tab 的唯一 pane
7. 退出 Bubble Tea
8. `agenthub` 进程结束，用户回到原 shell

当前 tab 保留，AgentHub 永远不关闭它。

### 12.2 启动失败

按与正常退出相同的 pane 清理逻辑执行，随后向原 shell 返回非零退出码。

### 12.3 信号与异常

- Ctrl+C：正常退出语义
- SIGTERM/SIGHUP：最佳努力清理后退出
- panic：顶层 recover 执行最佳努力清理并返回错误
- SIGKILL、机器宕机或 Herdr Server 崩溃：无法保证主动清理

## 13. 安全边界

- 不使用 shell 拼接用户 prompt
- 不把 prompt 放入进程 argv
- 不记录 prompt 正文
- 仅连接继承的 `HERDR_SOCKET_PATH`
- 所有变更使用明确 workspace/tab/pane ID
- 只关闭本次运行创建的 pane
- 任何无法确认 ownership 的 pane 都不得关闭
- 不执行 `herdr server stop`
- 不修改 Herdr 配置和 Agent integration

## 14. 代码结构建议

```text
cmd/agenthub/main.go
internal/app/             # 启动、状态机、依赖装配
internal/herdr/           # Socket API transport、请求和事件
internal/preflight/       # 环境与单 pane 校验
internal/layout/          # split/swap/split 与回滚
internal/agents/          # Agent 启动和状态映射
internal/broadcast/       # FIFO 和并发 fan-out
internal/tui/             # Bubble Tea model/update/view
internal/config/          # v1 默认值和未来配置模型
internal/run/             # run ID、信号和幂等清理
```

## 15. 未来扩展点

v1 内部保留配置模型，但不读取用户配置。后续可以增加：

```toml
version = 1

[[agents]]
name = "codex"
kind = "codex"
args = []

[[agents]]
name = "claude"
kind = "claude"
args = []
```

扩展任意数量 Agent 时，需要替换固定左右布局和固定二元广播结果；Herdr transport、生命周期和 FIFO 可以保持不变。

## 16. v1 验收标准

1. 在普通终端运行时无布局变更并返回明确错误
2. 在包含多个 pane 的当前 tab 中运行时无布局变更并返回明确错误
3. 在单 pane Herdr tab 中运行后形成上方左右 Agent、下方 TUI 的布局
4. Codex 和 Claude Code 都从启动目录启动
5. Enter 同时提交给两个 Agent
6. Shift+Enter 只插入换行，不提交
7. 连续发送 A、B 时两个 Agent 都按 A、B 顺序接收
8. 单侧提交失败不影响另一侧
9. `/exit` 和 Ctrl+C 都关闭两个 Agent pane
10. 退出后当前 tab 保留，原始 pane 恢复整屏并返回 shell
11. AgentHub 不修改其他 tab、workspace、worktree 或 Herdr 配置
