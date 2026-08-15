# AgentHub v1 实施方案

## 1. 目标与依据

本实施方案依据 [AgentHub v1 技术方案](./technical-design.md)，把实现拆成可独立开发、测试和验收的任务。

原则：

- 每个 task 保持可评审、可回滚
- 行为实现采用测试先行
- 单元测试、Fake Herdr 集成测试和真实 Herdr E2E 分层验证
- 在真实 E2E 通过前，不把“编译成功”表述为“功能完成”

## 2. 依赖关系

```text
T01 工程骨架与领域模型
 ├──────────────► T02 Herdr Socket 客户端
 │                 ├────────► T03 启动前检查与布局管理
 │                 ├────────► T04 Agent 生命周期
 │                 └────────► T05 广播 FIFO
 │
 └──────────────► T06 TUI 与按键

T03 + T04 + T05 + T06
          │
          ▼
T07 应用编排、退出与回滚
          │
          ▼
T08 自动化集成与真实 Herdr E2E
          │
          ▼
T09 文档、构建与发布准备
```

T02 和 T06 可以并行；T03、T04、T05 在 T02 完成后可以并行。

## 3. Task 列表

### T01：工程骨架与领域模型

**目标**

建立可编译、可测试的 Go 项目结构，冻结模块边界和核心数据结构。

**主要工作**

- 初始化 `go.mod`
- 建立 `cmd/agenthub` 和 `internal/*` 目录
- 定义应用状态：`preflight`、`layout_creating`、`agents_starting`、`ready`、`broadcasting`、`closing`、`exited`
- 定义 Agent、PaneOwnership、Broadcast、BroadcastResult、RunContext
- 定义 Herdr 接口，业务层不直接依赖具体 socket 实现
- 定义默认值：两个 Agent、30 秒启动超时、布局比例和消息大小上限
- 加入 `--help`、`--version` 的最小 CLI 框架

**交付物**

- `go.mod`
- `cmd/agenthub/main.go`
- 核心接口和领域类型
- 基础单元测试

**验收标准**

- 项目可构建
- 领域状态转换非法输入会返回错误
- 默认 Agent 顺序固定为 Codex、Claude

**验证命令**

```bash
go test ./...
go build ./cmd/agenthub
```

**依赖**

- 无

---

### T02：Herdr Socket API 客户端

**目标**

实现可并发请求、订阅事件且不会泄漏 goroutine 的 Herdr JSON Lines 客户端。

**主要工作**

- Unix Domain Socket transport
- request ID 生成与响应路由
- request connection 和 subscription connection 分离
- 实现所需方法：
  - `session.snapshot`
  - `pane.layout`
  - `pane.split`
  - `pane.swap`
  - `pane.close`
  - `pane.focus_direction`
  - `agent.start`
  - `agent.prompt`
  - `events.subscribe`
- 解析 Herdr success/error envelope
- context 超时与取消
- 消息上限和畸形 JSON 防护
- 未知字段兼容
- Fake Herdr Unix socket 测试服务器

**测试先行场景**

- 两个并发请求乱序返回仍能正确匹配
- Herdr error envelope 转换为结构化 Go error
- socket 断开后所有等待请求都收到错误
- context 取消不会遗留 pending request
- subscription event 不会被误当成普通响应
- 超大消息被拒绝

**交付物**

- `internal/herdr` transport、client、protocol types
- `internal/herdr/fake` 测试工具

**验收标准**

- 并发与断线测试通过
- `go test -race` 无数据竞争
- prompt 不经过 shell 或进程参数

**验证命令**

```bash
go test -race ./internal/herdr/...
```

**依赖**

- T01

---

### T03：启动前检查与布局管理

**目标**

保证 AgentHub 只在当前 Herdr 单 pane tab 中启动，并可靠生成/恢复目标布局。

**主要工作**

- 校验 `HERDR_ENV` 和全部 Herdr 上下文变量
- 绝对化启动 cwd
- 使用 snapshot/layout 验证当前 tab 恰好一个 pane
- 验证唯一 pane 等于 `HERDR_PANE_ID`
- 实现动态底部高度比例
- 实现 split down → swap → split right
- 从每次响应中读取并保存权威 pane ID
- 保持底部 source pane 焦点
- 实现幂等 `CloseCreatedPanes`
- 实现任意步骤失败后的逆向回滚

**测试先行场景**

- 普通终端环境拒绝启动且没有 Herdr 写请求
- 多 pane tab 拒绝启动且没有布局变化
- workspace/tab/pane 环境不一致时拒绝启动
- 三步布局成功后 ID 映射正确
- 第一次 split、swap、第二次 split 分别失败时都能安全回滚
- 重复清理不关闭 source pane
- 极小终端尺寸使用受限比例

**交付物**

- `internal/preflight`
- `internal/layout`
- 完整 Fake Herdr 测试

**验收标准**

- 任何失败路径都不关闭用户原始 pane
- 只关闭本次响应返回的新增 pane ID
- 布局操作不依赖焦点推断

**验证命令**

```bash
go test -race ./internal/preflight/... ./internal/layout/...
```

**依赖**

- T02

---

### T04：Agent 生命周期与事件状态

**目标**

在两个新 pane 中并发启动 Codex 和 Claude Code，并维护只用于显示的运行状态。

**主要工作**

- 生成符合 Herdr 约束的唯一 Agent 名称
- 并发调用 `agent.start`
- 固定 kind：`codex`、`claude`
- 启动 cwd 继承 AgentHub 启动目录
- 30 秒启动超时
- 订阅并映射 agent/pane 事件
- 处理 Agent 退出、pane 关闭和状态未知
- 启动失败触发布局回滚
- 不实现自动重启

**测试先行场景**

- 两个 Agent 都成功进入 ready
- 任意一个启动失败时整体失败
- 名称不会与另一次运行冲突且不超过长度限制
- working/idle/blocked/done/unknown 正确映射
- Agent 退出后标记 unavailable，但另一边仍可用
- 延迟到达的旧事件不会覆盖较新的状态

**交付物**

- `internal/agents`
- 生命周期和事件测试

**验收标准**

- 两个 `agent.start` 并发执行
- 两边都成功前不能发送消息
- 状态只影响展示，不阻塞广播

**验证命令**

```bash
go test -race ./internal/agents/...
```

**依赖**

- T02
- T01 中定义的 pane ID/ownership 领域类型

---

### T05：广播 FIFO 与并发 fan-out

**目标**

实现消息有序、单条双发、部分失败不回滚的广播核心。

**主要工作**

- 单 FIFO 队列
- 广播 sequence 分配
- 单条广播向两个 Agent 并发调用 `agent.prompt`
- 只等待提交响应，不配置 agent wait
- 两边提交完成后处理下一条广播
- 结构化记录每边成功/失败
- 不自动重试
- shutdown 时拒绝新消息并取消未开始项
- 禁止日志记录 prompt 正文

**测试先行场景**

- 单条消息同时触发两个调用
- 快速提交 A、B 时两个目标都按 A、B 接收
- 一边失败时另一边结果保留
- 一边响应很慢时下一条不会越过当前广播
- shutdown 后新广播被拒绝
- 正在提交的广播可以返回最终结果或明确取消结果

**交付物**

- `internal/broadcast`
- 顺序和并发测试

**验收标准**

- 每个目标的消息顺序稳定
- 不等待 Agent 回答状态
- 不产生隐式重试和重复消息

**验证命令**

```bash
go test -race ./internal/broadcast/...
```

**依赖**

- T02

---

### T06：Bubble Tea TUI 与键盘交互

**目标**

实现位于底部 pane 的输入区、状态展示和严格按键语义。

**主要工作**

- 引入 Bubble Tea v2、Bubbles textarea、Lip Gloss v2
- 实现 starting、ready、broadcasting、closing、error 视图
- Agent 状态栏
- 最近一次广播结果
- Enter 发送
- Shift+Enter 换行
- Ctrl+C 退出
- `/exit` 精确命令识别
- 纯空白不发送
- `/exit anything` 作为普通文本
- resize 和小尺寸降级
- 内存输入历史，不落盘
- TUI 与业务逻辑之间使用 message/command，不直接调用 socket

**测试先行场景**

- Enter 产生 submit command
- Shift+Enter 只修改 textarea
- `/exit` 和带空白的 `/exit` 触发 shutdown
- `/exit anything` 产生普通广播
- starting/closing 状态禁止发送
- 广播后输入框清空
- 部分失败结果正确渲染
- 小尺寸输出不出现负宽度或 panic

**交付物**

- `internal/tui`
- model/update/view 测试

**验收标准**

- Shift+Enter 与 Enter 行为不同
- TUI 不直接持有 Herdr transport
- 不把 prompt 写入日志或持久化文件

**验证命令**

```bash
go test -race ./internal/tui/...
```

**依赖**

- T01

---

### T07：应用编排、退出与回滚

**目标**

把 preflight、layout、Agent、broadcast 和 TUI 组合成一个可靠的单进程应用。

**主要工作**

- 应用依赖装配
- 完整启动状态机
- Bubble Tea 与后台事件桥接
- SIGTERM/SIGHUP 处理
- Ctrl+C 和 `/exit` 统一 shutdown
- 幂等清理协调器
- 关闭顺序：Claude pane → Codex pane → TUI quit
- 顶层 panic recovery 和最佳努力清理
- 正确退出码
- AgentHub source pane 恢复整屏后回到 shell

**测试先行场景**

- 完整 happy path
- preflight 失败不执行清理写操作
- layout 或 Agent 启动失败时回滚
- `/exit`、Ctrl+C、SIGTERM 都只清理创建的 pane
- 重复 shutdown 只执行一次实际关闭
- 用户手动关闭一个 Agent pane 后仍能退出
- Herdr socket 断开时返回明确错误

**交付物**

- `internal/app`
- `internal/run`
- 可运行的 `cmd/agenthub`

**验收标准**

- 所有退出路径都共享同一个 ownership-aware cleanup
- 当前 tab 不被关闭
- source pane 不被关闭
- 失败返回非零，正常 `/exit` 返回零

**验证命令**

```bash
go test -race ./...
go vet ./...
go build ./cmd/agenthub
```

**依赖**

- T03
- T04
- T05
- T06

---

### T08：自动化集成与真实 Herdr E2E

**目标**

分别证明协议逻辑、真实 Herdr 布局和真实 Agent 广播，不混淆证据层级。

**主要工作**

- 建立 Fake Herdr 端到端测试
- 使用隔离的 Herdr named session 做布局 E2E
- 在隔离 session 的单 pane tab 中启动 AgentHub
- 检查最终 layout：三个 pane、上下比例、左右比例和焦点
- 真实启动 Codex/Claude Code
- 广播唯一文本并检查两个 pane 都收到
- 执行 `/exit`
- 确认两个新增 pane 消失、source pane 保留、tab 保留
- 验证原有 workspace/tab 不受影响
- 记录真实 E2E 的前置条件和清理命令

**证据分层**

1. `go test`：单元和 Fake Herdr
2. `go test -race`：并发安全
3. Herdr layout E2E：真实 pane 生命周期
4. Real Agent E2E：真实 Codex/Claude prompt

**验收标准**

- 技术方案第 16 节的 11 条验收标准逐条有证据
- E2E 使用隔离 session，不修改用户正在工作的 Herdr tab
- 测试结束后只清理测试创建的资源

**验证命令示例**

```bash
go test -race ./...
go vet ./...
go build ./cmd/agenthub
```

真实 Herdr E2E 的命令在实现时根据最终测试 harness 固化，不在方案阶段虚构。

**依赖**

- T07

---

### T09：使用文档、构建与发布准备

**目标**

让用户能够安装、运行、理解限制并排查常见错误。

**主要工作**

- 编写 README
- 说明必须在 Herdr 单 pane tab 中启动
- 说明 Codex/Claude Code 和 Herdr 前置条件
- 说明 Enter、Shift+Enter、`/exit`、Ctrl+C
- 说明 AgentHub 不管理 worktree，Agent 自己遵守 `AGENTS.md`
- 常见错误和恢复方法
- 增加可复现构建命令
- 增加版本注入
- 根据需要补充 GoReleaser，但不作为核心功能阻塞项

**交付物**

- `README.md`
- 构建说明
- 发布前检查清单

**验收标准**

- 新用户只读 README 能完成启动和退出
- README 不宣称尚未验证的平台或真实 E2E
- 构建产物能输出版本信息

**验证命令**

```bash
go test -race ./...
go vet ./...
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --version
```

**依赖**

- T08

## 4. 推荐实施顺序

### 阶段 A：基础能力

1. T01 工程骨架
2. 并行实施 T02 Herdr client 和 T06 TUI

### 阶段 B：核心功能

3. 并行实施 T03 布局、T04 Agent、T05 广播
4. T07 应用编排

### 阶段 C：真实验证与交付

5. T08 集成和真实 E2E
6. T09 文档和构建发布

## 5. 每个 Task 的完成门槛

一个 task 只有同时满足以下条件才能标记完成：

1. 交付物已存在
2. 该 task 的测试先行场景已经覆盖
3. 指定验证命令以退出码 0 完成
4. `go test -race` 未发现数据竞争（适用 task）
5. 没有关闭或修改非 AgentHub 创建的 Herdr 资源
6. 文档与实际行为一致
7. 评审发现已经处理或明确记录

## 6. v1 发布门槛

- `go test -race ./...` 通过
- `go vet ./...` 通过
- `go build ./cmd/agenthub` 通过
- 普通终端和多 pane tab 的拒绝路径验证通过
- 单 pane tab 布局 E2E 通过
- Codex/Claude 真实 prompt E2E 通过
- `/exit` 和 Ctrl+C 恢复 source pane 的 E2E 通过
- 没有未说明的 pane/tab/workspace 副作用
- README 明确所有 v1 限制
