# AgentHub v2 实施方案

## 1. 目标与依据

本计划依据 [AgentHub v2 技术方案](./technical-design-v2.md)，把当前“固定双 Slot + `/agents` picker”的在途实现重构为：

- 1～8 个可配置候选 Agent
- 1～4 个动态活动实例
- 上方 Agent pane 始终平铺
- 底部常驻鼠标 Agent 控制栏
- 无 `/agents` 命令和 modal picker
- 紧凑 Codex 风格 Composer
- 动态 FIFO 广播目标
- 可验证的启用、关闭、回滚和 ownership 清理

实施必须采用测试驱动方式：先写或调整失败测试，再实现最小行为，再运行相关 `go test -race`。Fake Herdr、真实 Herdr、真实 Agent 的证据必须分层记录，不能用单元测试替代真实布局和真实 prompt 验证。

## 2. 当前基线与迁移原则

### 2.1 可复用能力

当前工作区已经包含大量未提交的 v2 在途修改，以下能力应保留并重构：

- 配置发现、严格 TOML 解析和 `--check-config`
- 通用 Agent Definition 和 Catalog
- Args 防御性复制与 `agent.start` 透传
- runtime name 和 generation 思路
- 动态 ownership 有序列表
- Agent ready 轮询
- 事件订阅和状态映射
- broadcaster FIFO、target snapshot 和 drain barrier
- Fake Herdr 与真实 E2E harness
- hook 不是 AgentHub 启动前置条件的文档结论

### 2.2 必须删除或改造的固定假设

- `[2]domain.AgentSlot`
- `[2]tui.SlotView`
- Slot 0 / Slot 1、左/右身份
- `SwitchAgent(slot, definitionID)`
- `BeginReplacement` / `CommitReplacement` 的双槽位替换语义
- `/agents` 命令分类
- `ActionOpenAgents`、`SwitchRequestMsg` 和 picker 状态
- `internal/tui/agent_picker.go` 及对应测试
- config 至少两个、initial 恰好两个的校验
- 始终只创建两个 Agent pane
- status line 中的 `idle` / `ready` 文本
- 每次广播结果额外 append 一行的渲染方式

不要在旧双 Slot 模型旁边新增第二套动态模型。相关类型、消息和测试应直接迁移，避免两个事实来源。

### 2.3 不允许的实现捷径

- 不使用 Herdr `layout.apply` 重排活动 pane；它会创建替换 tab，不能保留 live PTY、scrollback 和进程
- 不通过关闭并重启所有 Agent 实现 1～4 布局
- 不用 pane 顺序、焦点、label 或 runtime name 后缀推断身份
- 不把 Args 拼成 shell 字符串
- 不让鼠标 Agent 控件夺走 Composer 的键盘焦点
- 不为测试安装、卸载或升级 integration hook
- 不把 Fake 结果表述为真实 Agent E2E

## 3. 依赖关系

~~~text
T01 配置与 CLI
       │
       ├──────────────► T02 动态身份与 Active Set
       │                         │
       │                         ├────────► T04 动态广播
       │                         │
       └──────────────► T03 动态 BSP 布局
                                 │
T02 ─────────────────────────────┼────────► T06 App 启停事务
T03 ─────────────────────────────┤
T04 ─────────────────────────────┤
T05 常驻控制栏与 Composer ───────┘
                                              │
                                              ▼
                                      T07 Fake E2E / race
                                              │
                                              ▼
                                      T08 真实 Herdr E2E
                                              │
                                              ▼
                                      T09 文档与发布准备
~~~

T01～T05 可按依赖分批推进；T06 是核心汇合点。每次只允许一个 App membership mutation 在运行。

## 4. Task 列表

### T01：1～8 Catalog、CLI 与 1～4 活动数量规则

**目标**

把配置从“至少两个、initial 恰好两个”改为“1～8 个 Definition、1～4 个初始活动成员”，保持无配置 Codex + Claude 兼容。

**先写测试**

- 0 个 `[[agents]]` 被拒绝
- 1 个 Definition 合法并默认激活该 ID
- 2～8 个 Definition 合法
- 9 个 Definition 被拒绝
- `initial_agents` 长度 1、2、3、4 合法
- initial 为空时：
  - Catalog 1 个选择第一个
  - Catalog 2～4 个选择前两个
- initial 重复、未知 ID、空数组显式编码异常按既定 TOML 语义处理
- active order 始终按 Catalog 顺序，而不是 initial 数组顺序
- `--check-config` 输出 Definition 数量和初始活动 ID
- 非法配置不会连接 Herdr 或写 pane
- 自动发现只读取 `$HOME/.agenthub/config.toml`；旧 XDG/`~/.config` 路径不再读取
- `--help` 的 AI 配置提示词包含路径、schema、kind/args、initial_agents、
  凭据安全和校验命令

**实现工作**

- `MaxAgentDefinitions` 设为 8，活动上限继续使用 `MaxActiveAgents = 4`
- `validate` 接受 1～8 个 Definition
- `InitialAgents` 接受 1～4 个不同 ID
- `InitialDefinitions() (left,right)` 改为 `InitialDefinitions() []AgentDefinition`
- 返回 slice 时防御性复制
- 内置配置保持 Codex + Claude
- 默认配置路径改为 `$HOME/.agenthub/config.toml`，显式 `--config` 仍优先
- 更新 `testdata/example-config.toml` 为标准四 Agent 夹具
- 更新 CLI summary、帮助和错误文案，删除“左右”“两个”措辞；帮助内置可直接
  交给 AI Agent 的配置操作提示词

**主要文件**

~~~text
internal/config/config.go
internal/config/load.go
internal/config/validate.go
internal/config/*_test.go
internal/cli/cli.go
internal/cli/cli_test.go
testdata/example-config.toml
~~~

**验收**

- 1～8 Definition 与 1～4 active 数量边界分别有测试
- 默认配置仍输出 `codex, claude`
- 标准夹具通过 `--check-config`
- 临时 HOME 下能从 `.agenthub/config.toml` 加载，旧位置单独存在时回落 builtin
- AI 只拿到二进制并运行 `--help` 即能定位、编写并校验自定义配置
- 校验失败阶段无 Herdr 副作用

**验证**

~~~bash
go test -race ./internal/config/... ./internal/cli/...
go vet ./internal/config/... ./internal/cli/...
~~~

---

### T02：动态 Active Set、实例身份与 Args

**目标**

删除固定 Slot 身份，建立以 Agent ID + generation 为核心的动态活动集合。

**先写测试**

- Active Set 可以包含 1、2、3、4 个实例
- 第五个实例被拒绝
- 同一 Definition ID 不能重复活动
- 删除最后一个实例被拒绝
- 输出顺序按 Catalog 顺序
- `codex` 与 `codex-deepseek` 可同时活动且 kind 相同
- 同一 Definition 重启后 generation 递增
- runtime name 不包含空间位置，不因 pane swap 改变
- 不同 Definition/runtime generation 的名称唯一且满足 Herdr 长度限制
- Args 从 Definition 到 StartRequest 精确保序、防御性复制
- `TargetResult`、状态更新不再包含 Slot

**实现工作**

- `AgentSlot` 改为 `ActiveAgent`
- 新增 Active Set 值对象或 App 内部受锁集合
- 新增按 ID、pane ID、runtime name 查询
- `SlotStatusUpdate` 改为 `AgentStatusUpdate`
- runtime name 使用 run ID + agent token + generation
- 删除所有 `Slot int` 协议字段和 suffix 解析

**主要文件**

~~~text
internal/domain/domain.go
internal/domain/catalog.go
internal/domain/*_test.go
internal/agents/agents.go
internal/agents/status.go
internal/agents/*_test.go
internal/herdr/herdr.go
internal/herdrmock/client.go
~~~

**验收**

- 业务身份不依赖 pane 位置
- 同 kind 多 Definition 独立
- stale generation 可以被确定拒绝
- Args 契约保持

**验证**

~~~bash
go test -race ./internal/domain/... ./internal/agents/... ./internal/herdr/...
~~~

---

### T03：1～4 Agent BSP 布局与 ownership

**目标**

使用保留 live PTY 的 Herdr 原语，实现 1、2、3、4 Agent 规范布局，以及任意 Agent 的安全增加和删除。

**规范形状**

~~~text
N=1: A
N=2: right(0.5, A, B)
N=3: right(2/3, down(0.5, A, C), B)
N=4: right(0.5, down(0.5, A, C), down(0.5, B, D))
~~~

完整 tab 根节点继续是 top Agent area + bottom source TUI，底部目标高度固定约 7 行。

**先写测试**

- 初始 1、2、3、4 Agent 的 split 序列和返回 pane ID 正确
- 1→2 split A right
- 2→3 split A down 并调整根比例
- 3→4 split B down 并恢复 2×2 比例
- 4→3、3→2、2→1 使用规范删除叶子
- 删除任意 Agent 前正确生成 swap 计划
- 删除后剩余 pane 可按 Catalog 顺序交换到规范位置
- split/swap/ratio/close 每个失败点都有回滚或 degraded 预期
- close 失败时目标 pane 仍 owned
- candidate 创建后立即 owned
- source pane 永不 owned/closed
- shutdown 倒序关闭所有 active 和 candidate
- Fake 请求中从未出现 `layout.apply`

**实现工作**

- `layout.Manager.Create(ctx, count)` 返回动态 pane slice
- 新增 `BeginAdd`、`RollbackAdd`、`PrepareRemove`、`CommitRemove` 或等价小原语
- 基于权威 pane layout/snapshot 计算 leaf 和 swap
- 增加 `layout.set_split_ratio` Socket Client 方法和协议类型
- 必要时补充 pane layout 读取方法
- 每个成功 pane 写操作后更新 ownership
- 失败恢复使用独立短超时 context
- 对布局结构做显式校验，不能假设焦点和返回顺序

**主要文件**

~~~text
internal/layout/layout.go
internal/layout/layout_test.go
internal/herdr/herdr.go
internal/herdr/socket.go
internal/herdr/socket_test.go
internal/herdrmock/client.go
~~~

**验收**

- 1～4 均有确定布局
- 增减不重启其他 Agent
- 任意 Definition 都可关闭
- ownership 是唯一清理事实来源
- 不调用 `layout.apply`

**验证**

~~~bash
go test -race ./internal/layout/... ./internal/herdr/...
go vet ./internal/layout/... ./internal/herdr/...
~~~

---

### T04：动态广播目标与 membership barrier

**目标**

把 broadcaster 从两个 Slot 改为 1～4 个动态目标，同时保持批次 FIFO 和变更原子性。

**先写测试**

- 1、2、3、4 target fan-out
- 同一批并发，批次之间严格 FIFO
- target snapshot 在 Submit 时不可变
- BeginMutation 后拒绝新提交
- 已接受批次 drain 完成后才能变更目标
- 启用提交后下一批包含新 Agent
- 启用失败后下一批仍使用旧集合
- 关闭提交后下一批不包含已关闭 Agent
- 关闭失败后下一批仍包含目标 Agent
- mutation 与 shutdown 不死锁
- partial prompt failure 正确聚合 1～4 个结果
- 结果按 target snapshot 顺序输出

**实现工作**

- `Target` 删除 Slot，保留 AgentID + RuntimeName
- `TargetResult` 删除 Slot
- `BeginSwitch/EndSwitch` 重命名为 membership-neutral API，例如 `BeginMutation/EndMutation`
- target slice 全程复制
- 错误从 `ErrSwitching` 改为 `ErrUpdatingAgents`
- 继续禁止自动重试和 prompt 正文日志

**主要文件**

~~~text
internal/broadcast/broadcast.go
internal/broadcast/broadcast_test.go
internal/domain/domain.go
~~~

**验收**

- 每个 batch 只观察一个集合版本
- mutation 期间没有混合目标
- 1～4 target 与空 target 防御路径覆盖

**验证**

~~~bash
go test -race ./internal/broadcast/...
~~~

---

### T05：常驻鼠标控制栏、彩色状态与紧凑 Composer

**目标**

删除 picker，构建始终可见的 Agent 卡片行和 Codex 风格 Composer，并确保任意结果不会使顶部控制栏消失。

**先写测试：命令和键盘**

- 精确 `/exit` 仍退出
- `/exit anything` 广播
- `/agents` 和 `/agents anything` 都作为普通广播
- `OpenAgents` action 不再存在
- 方向键更新 textarea 光标，不改变 Agent 选择
- Space 输入空格，不启停 Agent
- Enter 发送、Shift+Enter 换行

**先写测试：控制栏与鼠标**

- 1～8 张卡片按 Catalog 顺序单行渲染
- active 显示 `✓` 与状态点，inactive 显示 `□`
- 不显示常驻 `idle`、`ready` 文本
- label 过长时按 cell width 截断且不换行
- ANSI style 和 CJK label 下 hitbox 坐标正确
- 左键点击整张卡片产生 `EnableAgentMsg` 或 `DisableAgentMsg`
- 点击空白、Composer、footer 不产生 Agent mutation
- 点击后 textarea 内容、光标和 focus 不变
- mutation 中重复点击被忽略并显示进度
- 启用点击返回的同一帧立即显示 `✓` + 黄色 pending 圆点；成功 ready 后转绿，
  失败回滚 `□`
- 最后一个 active 点击产生短错误，不发 Disable
- working/blocked 首次点击只 arm，第二次同卡片点击才 Disable
- arm 超时或点击其他卡片取消

**先写测试：Composer 和高度**

- Composer 有背景块、`›` prompt 和低亮 placeholder
- Composer 块上下各有 1 行同色留白、无边框；默认总高 3 行，内容达到上限时总高 5 行
- 5 行真实 PTY 视口下 padding 按 1/1、1/0、0/0 自适应，footer 始终存在
- padding 的普通空格使用同色 foreground/background + reverse，避免 renderer
  把背景行优化为 erase-line；真实 Herdr ANSI 必须出现背景单元
- textarea Base 与 CursorLine 使用相同背景，原始 ANSI 中不得出现默认黑色 cursor-line fill
- 默认 1 行，内容（含窄窗口折行）自适应 1～3 行；`›` 只出现在第一条视觉行，续行等宽空白对齐
- 最多 3 行，更多内容内部滚动
- View 总行数不超过 `WindowSizeMsg.Height`
- BroadcastResult 到达前后第一行都包含 `AgentHub` 和全部卡片
- `Last #N` 与帮助信息共用 footer，不增加一行
- 高度 6、7、8 以及宽度 40、80、120 时不 panic
- 空间不足时优先保留控制栏、Composer 光标和退出提示

**实现工作**

- 删除 `internal/tui/agent_picker.go` 和测试
- 删除 `picker` 字段、`SwitchRequestMsg` 和 `SwitchResultMsg`
- 新增 `AgentCardView`、hitbox 和 mouse click handler
- Bubble Tea View 启用 Alt Screen（`tea.View.AltScreen`）并设置 `MouseModeCellMotion`；AgentHub 从 source pane (0,0) 渲染，卡片行固定为局部 Y==0
- 只处理 `MouseClickMsg` 的左键
- 卡片操作后显式保持 textarea focus
- 新增集中 status-dot style 映射
- 在鼠标 click handler 中乐观写入 pending membership；card renderer 将 pending
  定义渲染为 checked + yellow，MutationResult 成功提交真实 active set、失败回滚
- 正常状态隐藏 App `ready` 文本
- Composer 使用全宽背景 style；空间足够时上下各 1 行块内 padding，短视口按
  bottom-first 自适应；删除控制栏与 Composer 间的独立 gap
- padding 使用 renderer-safe 普通空格（同色前景/背景 + reverse），不得使用
  NBSP 或零宽字符
- 显式覆盖 textarea `Focused.CursorLine` 背景，避免默认 dark style 形成黑条
- 根据 WindowSize 计算固定行预算
- footer 合并 help、last result、confirm、progress 和 error

**主要文件**

~~~text
internal/command/command.go
internal/command/command_test.go
internal/tui/tui.go
internal/tui/tui_test.go
internal/tui/agent_picker.go        # 删除
internal/tui/agent_picker_test.go   # 删除
internal/run/model.go
internal/run/model_test.go
internal/run/run.go
~~~

**验收**

- 不存在 `/agents` 用户入口
- Agent 变更只由鼠标卡片发起
- 键盘文本编辑不受影响
- 状态栏发送后永不消失
- 底部 TUI 目标高度约 7 行

**验证**

~~~bash
go test -race ./internal/command/... ./internal/tui/... ./internal/run/...
~~~

---

### T06：App Enable/Disable 编排与事件一致性

**目标**

把 `SwitchAgent` 重构为动态 `EnableAgent` / `DisableAgent`，组合配置、布局、Agent 启动、广播 barrier、事件索引和 TUI 消息。

**先写测试：Setup**

- 一个初始 Agent 创建一个 pane 并 ready
- 默认四 Definition 只启动前两个
- initial 指定 1、2、3、4 个时启动对应成员
- 运行实例和 pane 空间顺序按 Catalog 顺序
- 任一初始启动失败清理所有 owned pane

**先写测试：Enable**

- 1→2、2→3、3→4 成功
- 启用已经 active 的 ID 拒绝
- 第五个 active 拒绝
- 未知 Definition 拒绝
- deepseek 精确收到 kind `codex` 和 Args
- pi 精确收到 kind `pi` 和空 Args
- split、subscribe、start、ready、swap、ratio 失败分别回滚
- 候选失败后旧 target set 不变
- 成功后 target set 原子增加

**先写测试：Disable**

- 4→3、3→2、2→1 成功
- 关闭任意空间位置的 Agent 成功
- 关闭最后一个拒绝
- prepare swap 失败保持旧集合
- close 失败尝试恢复位置并保持旧集合
- close 成功后规范化失败不再广播到已关闭 runtime
- 关闭成功后 pane 从 ownership 和事件索引删除

**先写测试：并发和事件**

- 并发启用/关闭串行化或明确拒绝
- mutation 与 Submit 不产生混合 target
- shutdown 等待 mutation 收敛并清理 candidate
- candidate 事件提交前不更新 active UI
- 旧 pane 延迟事件被忽略
- 同 Agent 旧 generation 事件被忽略
- click 产生的旧异步结果不能覆盖更新后的卡片

**实现工作**

- App 持有动态 `[]ActiveAgent` 或 map + Catalog order projection
- `Slots()` 改为 `ActiveAgents() []ActiveAgent`
- `SwitchAgent` 改为 `EnableAgent` / `DisableAgent`
- `switchMu` 改为 `mutationMu`
- `StateSwitching` 改为 `StateUpdatingAgents`
- pane/name index 保存 Agent ID + generation
- 每次 commit 同时更新 Active Set、indexes、targets 和 TUI snapshot
- run bridge 处理 Enable/Disable request/result
- shutdown 与 mutation 共享串行边界

**主要文件**

~~~text
internal/app/app.go
internal/app/app_test.go
internal/app/switch_test.go        # 删除或重命名重写
internal/run/model.go
internal/run/model_test.go
~~~

**验收**

- App 没有 Slot 数量常量
- 任意活动集合变更都有成功和失败测试
- 关闭成功后的事实优先于后续布局美化失败
- 旧事件不会污染当前状态

**验证**

~~~bash
go test -race ./internal/app/... ./internal/run/...
go vet ./...
~~~

---

### T07：Fake Herdr 全链路、鼠标交互与 race

**目标**

用 Fake Herdr 证明动态布局、鼠标卡片、Args、广播目标、失败回滚和清理，不依赖真实进程。

**标准夹具**

~~~toml
version = 1
initial_agents = ["codex", "claude"]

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
~~~

**Fake E2E 主序列**

~~~text
启动 codex / claude（2）
  │
  ├──广播 #1 → codex / claude
  ├──鼠标点击 codex-deepseek（启用，2→3）
  ├──断言 kind=codex，args=[--profile, deepseek]
  ├──广播 #2 → codex / claude / codex-deepseek
  ├──鼠标点击 pi（启用，3→4）
  ├──断言 kind=pi，args=[]
  ├──广播 #3 → 四个 Agent
  ├──鼠标点击 claude（关闭，4→3）
  ├──广播 #4 → codex / codex-deepseek / pi
  ├──关闭 codex-deepseek（3→2）
  ├──关闭 pi（2→1）
  ├──尝试关闭最后的 codex → 拒绝
  ├──广播 #5 → codex
  └──/exit → 只关闭 owned Agent pane，保留 source/tab
~~~

每一步必须断言：

- 控制栏第一行仍存在
- active checkbox 和状态点正确
- Composer 文本未被鼠标点击破坏
- pane 数量和 BSP 形状正确
- target snapshot 正确
- runtime name 和 generation 正确
- ownership 与真实 active/candidate 一致

**独立失败用例**

- deepseek split 失败
- deepseek start 失败
- deepseek ready 超时
- pi ratio 失败
- disable prepare swap 失败
- disable close 失败
- disable close 成功但 canonicalize 失败
- mutation 中 shutdown
- 广播 drain 超时
- stale event 到达

失败用例必须从干净的初始状态独立执行，不复用主序列尾部状态。

**Race 压测**

- 多 goroutine Submit
- Submit 与 Enable/Disable 竞争
- Enable 与 Disable 竞争
- event stream 与 close/enable 竞争
- shutdown 与 mutation 竞争

**主要文件**

~~~text
internal/e2e/fake_e2e_test.go
internal/herdr/fake/server.go
internal/herdrmock/client.go
internal/app/*_test.go
internal/tui/*_test.go
~~~

**验收**

- 技术方案第 22 节每条都有自动化证据映射
- Fake server 记录 split/swap/close/ratio/start/prompt
- 没有 `layout.apply`
- race detector 通过

**验证**

~~~bash
go test -race ./...
go vet ./...
go build ./cmd/agenthub
~~~

---

### T08：真实 Herdr 与真实 Agent E2E

**目标**

在隔离 Herdr session/tab 中证明真实 1～4 pane、真实 Agent 启动、真实 prompt、动态关闭和 ownership 清理。

**前置检查**

- 读取 `herdr --version` 和 `herdr api schema --json`
- 确认协议仍支持所需 split/swap/close/layout ratio/agent API
- 确认 `codex`、`claude`、`pi` 可执行
- 确认 Codex `deepseek` profile 可交互启动
- 记录测试前 `herdr integration status`
- 使用隔离 session 和专用临时配置，不操作用户工作 tab
- 配置和日志不包含凭据

**2026-08-15 当前开发机 integration 快照**

| Agent | integration | 预期状态来源 |
|---|---|---|
| `codex` / `codex-deepseek` | not installed | 前台进程与屏幕检测 |
| `claude` | current v7 | 屏幕检测生命周期；hook 提供 session identity |
| `pi` | current v8 | extension 生命周期与 session identity |

该表只是一份日期快照，不是永久常量。真实 E2E 必须在运行前重新读取，在运行后再次读取并断言完全一致。测试不得安装、卸载或升级 hook。

**真实主序列**

1. 以标准四 Agent 配置启动，初始 codex + claude
2. 验证底部 TUI 约 7 行、Composer 紧凑、两个 Agent pane 平铺
3. 在 Composer 中验证中文、Space、左右方向键；保持中间光标时点击卡片，
   再插入字符证明内容与编辑位置未改变；用 Shift+Enter 验证两行且不提交
4. 发送唯一消息 `AH-E2E-1`，确认两个 Agent 接收
5. 鼠标点击 codex-deepseek 卡片，验证 2→3 布局和 `--profile deepseek`
6. 发送 `AH-E2E-2`，确认三个 Agent 接收
7. 鼠标点击 pi 卡片，验证 3→4 的 2×2 布局
8. 发送 `AH-E2E-3`，确认四个 Agent 接收
9. 观察至少一次真实状态颜色变化，控制栏仍在第一行
10. 关闭 claude，验证 4→3 且其他 Agent 进程/会话未重启
11. 逐步关闭到只剩 codex，验证 3→2→1
12. 尝试关闭最后一个 Agent，验证拒绝
13. 发送 `AH-E2E-4`，仅 codex 接收
14. `/exit`，确认所有 owned Agent pane 消失，source pane 和 tab 保留
15. 重新读取 integration status，与前置快照比较

自动化 `pane.read --format ansi` 验收行结构、prompt、文本、键盘/鼠标行为，
并要求所有实际存在的 padding 行带 Composer 背景单元；Go 单测同时约束
renderer-safe padding。最终颜色与 Codex 风格差异仍由真实 Ghostty 截图人工确认。

**working/blocked 确认扩展场景**

- 让一个真实 Agent 进入 working 或 blocked
- 第一次点击只显示 footer 确认
- Composer 内容和光标保持
- 第二次点击同卡片才关闭
- 若场景难以稳定自动触发，记录为人工 TUI 证据，但单元/Fake 测试仍是发布硬门槛

**真实证据必须记录**

- Herdr 版本和 protocol
- session/workspace/tab/source pane ID
- 每一步 active Agent ID、pane ID、runtime name 和 generation
- pane layout snapshot
- start kind 和非敏感 Args
- `interactive_ready`
- prompt 目标与结果
- 其他 Agent PID/runtime 在布局变更前后保持
- cleanup 后剩余 pane
- integration 前后快照

**失败注入**

真实 E2E 至少执行一个无破坏失败：

- 使用一个必然失败的安全参数或 Fake 可控边界
- 证明候选被关闭、旧活动 Agent 和广播目标保留

如果真实 Agent 外部服务、账号或网络不可用，必须明确标为外部阻塞；Fake 通过不能替代真实 PASS。

**验收**

- 真实完成 2→3→4→3→2→1
- 其他活动 Agent 不被重启
- 四种配置 kind/Args 符合预期
- prompt 和状态事件真实可见
- 清理只影响测试 owned pane
- integration 前后不变

---

### T09：README、证据和发布准备

**目标**

让用户能从文档准确理解配置、常驻卡片、鼠标启停、Composer、动态布局和安全边界。

**实现工作**

- 更新中文 README
- 更新英文 README
- 更新界面截图
- 最终真实 Ghostty 截图使用 `docs/images/agenthub-v2-ghostty.png`，并在证据文档
  记录 SHA-256 与视觉核对结论
- 更新完整 `config.toml` 示例
- `--help` 增加可直接交给 AI Agent 的自定义配置提示词，覆盖默认路径、Agent
  kind/args、initial_agents、安全边界与 `--check-config`
- 说明 1～8 候选配置与 1～4 initial/active 规则
- 说明点击整张卡片启用/关闭
- 说明 working/blocked 二次点击
- 删除 `/agents` 所有说明
- 删除方向键/Space Agent 快捷键说明
- 说明状态圆点而非状态文字
- 说明 Composer 内容 1～3 行、padding 随真实视口自适应以及 footer 固定保留
- 说明运行期启用状态不会写回配置
- 说明关闭 Agent 会终止其当前会话
- 说明 Args 不经 shell 且不应放秘密
- 更新 `--help`
- 更新 `docs/e2e-evidence.md`，严格区分 Fake 与真实证据

**文档测试**

- README 配置可以通过 `--check-config`
- 中英文命令、数量、UI 文案一致
- 仓库中除历史 v1 文档外不再宣称 v2 固定双 Slot
- v2 文档和 README 不再出现 `/agents` 作为功能入口
- 截图中 Agent 控制栏、Composer 和实际渲染一致

**验收**

- 无配置用户仍可直接启动
- 新用户只需鼠标点击卡片
- 文档不承诺 `layout.apply` 保留会话
- Fake、真实 Herdr、真实 Agent 的证据层级清晰

**验证**

~~~bash
go test -race ./...
go vet ./...
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --version
./bin/agenthub --config ./testdata/example-config.toml --check-config
rg -n "/agents|fixed.*slot|固定双槽位|两个活动" README.md README.en.md docs/technical-design-v2.md docs/implementation-plan-v2.md
~~~

rg 命中只能是明确说明该旧功能已删除的迁移文字，不能是仍指导用户使用的内容。

## 5. 推荐实施阶段

### 阶段 A：模型迁移

1. T01 配置和 CLI
2. T02 Active Set 和身份

阶段门槛：

- 1～8 Catalog 与 1～4 active 配置规则通过
- 固定 Slot 类型从 domain 移除
- Args 契约保持

### 阶段 B：独立基础设施

3. T03 动态 BSP 布局
4. T04 动态 broadcaster
5. T05 常驻 TUI 和 Composer

阶段门槛：

- layout 可以独立完成 1→2→3→4→3→2→1
- broadcaster 可以原子替换 1～4 targets
- TUI mouse tests 和固定高度 tests 通过
- `/agents` picker 已删除

### 阶段 C：App 汇合

6. T06 Enable/Disable 编排
7. T07 Fake E2E 和 race

阶段门槛：

- 所有失败注入有明确不变量
- shutdown 与 mutation race 通过
- Fake 主序列完成

### 阶段 D：真实证明和发布

8. T08 真实 Herdr E2E
9. T09 文档与发布准备

阶段门槛：

- 真实 Agent 完成动态布局、广播和清理
- 中英文文档与实际 UI 一致

## 6. 每个 Task 的完成门槛

每个 Task 同时满足以下条件才算完成：

1. 先看到相关测试失败，再实现行为
2. 相关单元测试通过
3. 相关包 `go test -race` 通过
4. `go vet` 没有新增问题
5. happy path 和关键失败路径都有测试
6. 不依赖焦点、UI 文案、pane 顺序或 name suffix 推断身份
7. 不记录 prompt 正文、凭据和完整敏感 Args
8. 不修改 integration hook
9. 不把 Fake 结果当作真实 Agent 证据
10. 更新进度日志，说明本 Task 的测试、实现和剩余风险

## 7. 建议提交边界

若用户之后要求提交，建议边界：

1. `config: support one to four initial agents`
2. `domain: replace fixed slots with active agent set`
3. `layout: add live-pty-safe dynamic bsp operations`
4. `broadcast: generalize membership snapshots`
5. `tui: add persistent mouse agent cards and compact composer`
6. `app: orchestrate transactional agent enable and disable`
7. `test: cover dynamic lifecycle and real herdr e2e`
8. `docs: document mouse controls and dynamic layouts`

当前任务未授权 commit、push 或 PR；实现过程中只修改工作区，除非用户另行明确要求。

## 8. 回归检查清单

### 8.1 启动与配置

- [ ] 普通终端拒绝启动且无布局写入
- [ ] 多 pane tab 拒绝启动且无布局写入
- [ ] 无配置启动 Codex + Claude
- [ ] 1 个 Definition 可以启动
- [ ] 4 个 Definition 可以加载
- [ ] 5 个 Definition 被拒绝
- [ ] initial 长度 1～4 正确
- [ ] 非法配置在 Herdr 写操作前失败
- [ ] Args 精确保序

### 8.2 布局与 ownership

- [ ] 1 Agent 全宽
- [ ] 2 Agent 左右
- [ ] 3 Agent 面积接近的 BSP
- [ ] 4 Agent 2×2
- [ ] 任意 Agent 可以关闭
- [ ] 增减不重启其他 Agent
- [ ] 不使用 `layout.apply`
- [ ] candidate 立即 owned
- [ ] source pane 永不关闭

### 8.3 TUI

- [ ] 全部配置 Agent 始终显示
- [ ] 卡片 active/inactive 标记正确
- [ ] 状态只显示颜色圆点，不显示常驻 idle/ready
- [ ] 整张卡片可点击
- [ ] 点击不改变 Composer
- [ ] 方向键和 Space 正常编辑文本
- [ ] working/blocked 二次点击
- [ ] 最后一个 Agent 不可关闭
- [ ] `/agents` picker 和帮助已删除
- [ ] Composer 内容 1～3 行、块内 padding 随视口自适应
- [ ] Last 结果不增加 View 高度
- [ ] 发送后第一行不消失

### 8.4 App 与广播

- [ ] Enable 1→2→3→4
- [ ] Disable 4→3→2→1
- [ ] 第五个 active 被拒绝
- [ ] 最后一个关闭被拒绝
- [ ] Enable 失败旧集合不变
- [ ] Disable 关闭前失败旧集合不变
- [ ] 关闭成功后不再广播到旧 runtime
- [ ] stale generation 事件忽略
- [ ] 同批 target snapshot 不混合
- [ ] mutation/shutdown 不死锁

### 8.5 真实 E2E

- [ ] codex 和 claude 初始启动
- [ ] codex-deepseek 使用 `--profile deepseek`
- [ ] pi 启动
- [ ] 四 Agent 同批广播
- [ ] 其他 Agent PID/runtime 在重排后保持
- [ ] 状态颜色真实变化
- [ ] `/exit` 清理 owned pane
- [ ] integration 前后快照一致

## 9. 发布阻塞项

存在任一项不得宣称 v2 完成：

- 仍有固定 `[2]AgentSlot` 或 `SwitchAgent(slot, id)`
- `/agents` picker 仍可进入
- Agent 点击依赖方向键/Space 模式
- 发送结果后控制栏会滚出
- 使用 `layout.apply` 导致 Agent 重启
- 启用失败污染旧 target set
- 关闭失败仍移除 target
- 关闭成功后仍广播到旧 runtime
- candidate pane 未进入 ownership
- stale event 能覆盖当前 generation
- 只通过 Fake，没有真实 Herdr/Agent 证据
- 测试改变 integration hook 状态
- 中英文 README 与实际 UI 不一致

## 10. 完成定义

v2 只有在以下结果全部成立时才完成：

1. 1～8 Agent Catalog、1～4 initial/active 和 Args 契约全部实现
2. 上方 1～4 个活动 Agent 始终平铺
3. 顶部常驻鼠标卡片是唯一 Agent 变更入口
4. `/agents` 命令和 picker 删除
5. 状态以 Herdr 语义颜色圆点显示
6. Composer 紧凑且发送后控制栏不消失
7. Enable/Disable 保持 broadcast snapshot 原子性
8. 增减 Agent 不重启其他仍活动 Agent
9. ownership、generation、shutdown 和失败路径通过 race 测试
10. `go test -race ./...`、`go vet ./...`、build 和 config check 通过
11. 真实 Herdr E2E 完成 2→3→4→3→2→1、prompt 和清理
12. integration 前后状态一致
13. 中英文文档、截图和实际行为一致
