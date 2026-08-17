# AgentHub v2 TUI 两项问题改造方案

- 状态：已完成。修复已通过真实 Herdr E2E（2026-08-17 在隔离单 pane tab
  `w1:t6` 执行，全部步骤 PASSED，证据见
  docs/e2e-evidence.md「真实 Herdr E2E 验收与 Composer 自适应」）。
  真实 Ghostty 窗口截图与视觉复核也已通过，证据为
  `docs/images/agenthub-v2-ghostty.png`。
- 适用代码：当前 AgentHub v2 在途实现
- 关联设计：[AgentHub v2 技术方案](./technical-design-v2.md)
- 关联计划：[AgentHub v2 实施方案](./implementation-plan-v2.md)

## 1. 背景与目标

当前通过以下命令运行四 Agent 配置时：

```bash
./bin/agenthub --config testdata/example-config.toml
```

实际 TUI 暴露了两个问题：

1. 点击上方 Agent 卡片没有启用或关闭效果。
2. 输入区域与 Codex TUI 差异明显：默认占两行、每行重复 `›`、背景块和整体高度显得臃肿。

本次改造只修复这两个交互问题，并同步修正底部 pane 的高度实现偏差。完成后应达到：

- Agent 卡片在真实 Herdr pane 中可以直接鼠标点击。
- 点击后卡片状态、真实 Agent pane 和广播目标一致更新。
- Composer 内容空输入时为一行，输入增加时自适应到最多三行；外层上下各有
  一行同色留白，因此完整 Composer 块为 3～5 行。
- `›` 只显示在第一条视觉行，续行与文本起始位置对齐。
- Agent 控制栏始终可见，发送消息后不会消失。
- 底部 source pane 目标高度约 7 行，不再在普通终端优先占 12 行。

## 2. 不在本次范围内

- 不恢复 `/agents` 命令或 Agent 选择弹窗。
- 不增加方向键、Space、F2 等 Agent 快捷键。
- 不改变 1～4 Agent、至少保留一个活动 Agent的业务规则。
- 不修改动态 BSP 布局、广播 FIFO、generation 或 ownership 语义。
- 不实现图片附件、Markdown 输入或 Codex TUI 的其他完整能力。
- 不安装、卸载或升级 Herdr integration hook。

## 3. 现状证据与根因

### 3.1 Agent 点击无效

当前 `internal/tui/tui.go` 的鼠标处理只在以下条件下命中卡片：

```go
msg.Y == 0
```

但程序当前以 Bubble Tea inline renderer 运行。在真实终端中，TUI 是从当前光标所在行开始绘制的，鼠标消息的行坐标不是必然从 AgentHub View 的第 0 行开始。因此用户点击肉眼可见的第一行时，实际 `msg.Y` 可能不是 `0`，命中逻辑直接忽略该事件。

现有单元测试和 Fake E2E 都人工构造 `Y: 0`，只能证明卡片 X 坐标与业务消息转换正确，不能证明真实 inline 终端坐标正确。因此测试通过但真实点击失败。

### 3.2 Composer 外观不符合目标

当前实现存在以下偏差：

- `textarea.Prompt = "  › "`；Bubbles textarea 会在每条显示行前渲染 Prompt，因此第二行也出现 `›`。
- 默认 `SetHeight(2)`，即使内容为空也会渲染两行。
- 自适应高度仅统计 `\n`，没有统计因窗口变窄产生的视觉折行。
- Composer 外层只设置背景色，没有保证背景块按 pane 宽度填充。
- View 在控制栏与 Composer 之间固定增加空行，同时底部 pane 高度可能达到 12 行，放大了输入区臃肿感。

### 3.3 底部高度与 v2 设计不一致

`internal/config/config.go` 当前设置：

```go
BottomHeightTargetMin = 7
BottomHeightTargetMax = 12
```

`TopRatio` 在大多数正常终端高度下优先选择 12 行，与 v2 文档“底部目标约 7 行”不一致，也减少了上方 Agent pane 的可用空间。

## 4. 技术决策

### 4.1 使用 Alt Screen 建立稳定坐标系

在 `tui.Model.View()` 返回的 `tea.View` 中同时设置：

```go
v.AltScreen = true
v.MouseMode = tea.MouseModeCellMotion
```

项目使用 Bubble Tea v2，Alt Screen 应通过 `tea.View.AltScreen` 声明，而不是旧版 `tea.WithAltScreen()` ProgramOption。

在 Herdr 中，AgentHub 运行于独立 source PTY/pane。启用 Alt Screen 只接管该 pane 的可视区域，不应覆盖其他 Agent pane。它带来三个直接收益：

- AgentHub View 从 source pane 的 `(0,0)` 开始渲染，卡片行稳定为 `Y == 0`。
- 鼠标坐标与 View 坐标一致，现有按 cell 计算的 X hitbox 可以继续使用。
- 每次重绘覆盖当前 source pane，避免历史 inline 输出把控制栏向下推或使其消失。

保留 `handleClick` 只接受左键、卡片行和卡片 X 区间的现有规则。不要引入“猜测当前 inline 起始行”的偏移量状态。

### 4.2 Composer 改为 1～3 行动态高度

使用 Bubbles textarea 自带的视觉行高度机制：

```go
ta.DynamicHeight = true
ta.MinHeight = 1
ta.MaxHeight = 3
ta.SetHeight(1)
```

删除基于 `strings.Count(value, "\n")` 的 `adjustComposerHeight`。textarea 的动态高度会同时处理显式换行与窗口宽度造成的视觉折行。

行为定义：

- 空输入或单视觉行：1 行。
- 两条视觉行：2 行。
- 三条及以上视觉行：最多 3 行，超出部分在 textarea 内滚动。
- Enter 发送、Shift+Enter 换行保持不变。

### 4.3 Prompt 只显示一次

使用 `SetPromptFunc` 代替静态 `Prompt`：

- 第 0 条视觉行返回 `"  › "`。
- 后续视觉行返回等宽空白。
- prompt width 固定为 4 cells，保证中英文文本和续行左侧对齐。

不在 textarea 外部拼接独立 prompt，避免光标、选择、滚动和宽度计算出现两套坐标。

### 4.4 Composer 背景完整铺满

- textarea 宽度根据 `WindowSizeMsg.Width` 扣除必要边距后设置。
- Composer 容器用当前 pane 宽度渲染，使背景覆盖完整可用行，而不是只覆盖已有字符。
- Prompt 使用 accent 色；placeholder 使用低亮度颜色；正文和光标继续由 textarea focused styles 管理。
- padding 使用普通 ASCII 空格、相同前景/背景色和 reverse 属性，阻止 Ultraviolet
  把纯空格背景行优化成 erase-line；不得使用 NBSP、零宽字符等隐藏填充。
- 不增加边框和水平分隔线。

目标结构：

```text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]

  › 输入消息
Enter 发送  Shift+Enter 换行  /exit 退出
```

输入两行时：

```text
  › 第一行
    第二行
```

### 4.5 底部 pane 目标统一为约 7 行

将 7～12 行区间收敛为单一目标 7 行；`TopRatio(tabHeight)` 按 `(tabHeight - 7) / tabHeight` 计算，并仅为极小或极大终端保留安全 clamp。

由于 Herdr split ratio 和终端行数存在取整，实际允许约 6～8 行，但正常终端不应再主动选择 12 行。

## 5. 实施任务

### R01：先补充回归测试

主要文件：

```text
internal/tui/tui_test.go
internal/run/model_test.go
internal/config/config_test.go
internal/e2e/fake_e2e_test.go
```

新增或调整测试：

- `View().AltScreen == true`。
- `View().MouseMode == tea.MouseModeCellMotion`。
- 卡片行仍为 View 第 0 行，卡片 X hitbox 与 CJK/ANSI cell width 一致。
- 默认 Composer 高度为 1。
- 显式换行和窄窗口折行可增长到 2、3 行，超过后不再增长。
- 渲染结果中 `›` 只出现一次，续行使用等宽缩进。
- Composer 背景块渲染宽度与可用 pane 宽度一致。
- 点击卡片前后 textarea value、cursor、focus 不变。
- BroadcastResult 和 mutation result 前后，View 第 0 行始终包含 `AgentHub`。
- `TopRatio` 在典型终端高度下产生约 7 行的 bottom pane。
- Fake E2E 继续覆盖 enable、disable、最后一个 Agent 拒绝、广播目标变化。

现有所有只构造 `Y: 0` 的测试必须被明确标注为“Alt Screen 局部坐标测试”，不能继续把它们描述为真实终端鼠标 E2E。

### R02：修复真实鼠标坐标

主要文件：

```text
internal/tui/tui.go
internal/run/run.go          # 仅当 View 声明无法透传时才需要修改
```

实施内容：

- 在 `tea.View` 上启用 Alt Screen。
- 保持 cell-motion mouse mode。
- 保留卡片行 `Y == 0` 的清晰契约。
- 不增加键盘 Agent 导航状态。
- 不让鼠标点击改变 Composer 内容、光标或 focus。

### R03：重构 Composer

主要文件：

```text
internal/tui/tui.go
internal/tui/theme.go
internal/tui/tui_test.go
```

实施内容：

- 静态两行改为动态 1～3 行。
- 使用 `SetPromptFunc` 实现单次 prompt。
- 删除手工换行计数高度逻辑。
- 修正宽度与背景填充。
- 保持 Enter、Shift+Enter、方向键、Space 和 `/exit` 现有语义。

### R04：修正底部高度

主要文件：

```text
internal/config/config.go
internal/config/config_test.go
internal/layout/layout_test.go
```

实施内容：

- normal terminal 的 bottom target 改为约 7 行。
- 更新不同 tab height 的 ratio 测试。
- 不改变上方 1～4 Agent BSP 形状和 live PTY 保留语义。

### R05：文档与真实验证

需要同步：

```text
docs/technical-design-v2.md
docs/implementation-plan-v2.md
docs/e2e-evidence.md
README.md
README.en.md
```

只更新实际受影响的 Composer 高度、Alt Screen 鼠标契约和 bottom target，不重写其他 v2 设计。

## 6. 验证方案

### 6.1 静态、单元、Fake E2E

```bash
gofmt -w <本次修改的 Go 文件>
go test -race ./internal/tui/... ./internal/run/... ./internal/config/... ./internal/layout/...
go test -race ./...
go vet ./...
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --config ./testdata/example-config.toml --check-config
```

必须记录每条命令的退出状态。局部测试通过不能替代全量 race、build 或真实 Herdr 证据。

### 6.2 真实 Herdr 鼠标验收

只能在重新确认的隔离单 pane tab 中执行，不能复用历史 tab ID，也不能触碰其他用户 pane：

1. 记录测试前 tab/pane snapshot、Agent PID/runtime 和 integration hook 状态。
2. 启动四 Agent 配置，初始活动 Codex + Claude。
3. 真实点击 `codex-deepseek` 卡片。
4. 观察卡片从 `□` 变为 `✓`，真实 pane 从 2 变为 3，并确认启动参数包含 `--profile deepseek`。
5. 发送唯一消息，确认新 Agent 加入广播。
6. 真实点击一个 idle 活动 Agent，确认卡片、pane 和下一批广播目标同步移除。
7. 在 Composer 中输入中英文、Space、方向键和 Shift+Enter，确认鼠标操作没有破坏文本或光标。
8. 连续发送至少两次消息，确认 AgentHub 控制栏仍在第一行。
9. 验证内容区空输入为一行、多行最多三行、续行没有第二个 `›`；外层上下
   留白使完整块为 3～5 行。
10. `/exit` 后只清理 AgentHub owned pane，保留 source pane/tab。
11. 对比测试前后 integration hook 状态必须完全一致。

真实鼠标点击是本次发布硬门槛。只用 `CardHitboxes()` 构造 `MouseClickMsg{Y: 0}` 的 Fake 测试不能证明问题已修复。

## 7. 验收标准

- [x] 真实 Herdr/Ghostty 中点击未活动 Agent 可以启用。
- [x] 点击活动 Agent 可以按既有规则关闭，最后一个 Agent 仍被拒绝。
- [x] 点击后卡片、pane、active set 和广播目标一致。
- [x] 点击未活动 Agent 后立即显示 `✓` + 黄色 pending 圆点；ready 后转绿，
      失败回滚 `□`，pending 期间重复点击无效。
- [x] AgentHub 控制栏在发送和状态变化后始终存在。
- [x] Composer 内容区默认一行、最多三行；空间足够时完整背景块为三到五行，
      短视口 padding 自适应且 footer 不丢失（单元测试 + 真实 E2E）。
- [x] `›` 只出现在第一条视觉行。
- [x] Composer 原始 ANSI 在每行使用一致背景、完整铺满且没有边框（单元测试 +
      真实 Herdr ANSI cell snapshot）。
- [x] 真实 Ghostty 截图确认块状颜色和间距符合 Codex 风格。
- [x] 键盘文本编辑行为不受 Agent 控制影响。
- [x] 正常终端底部 pane 约 7 行，不再以 12 行为默认目标。
- [x] 相关局部测试、全量 race、vet、build 和 config check 全部通过。
- [x] 真实验证证据与 Fake/单元证据分层记录。
- [x] 未改动或清理用户现有的其他 v2 在途修改。

> 说明：真实 E2E 发现 Herdr 分屏创建的 pane 实际 PTY 视口比布局 rect 少 2
> 行（分隔线占用），7 行 rect 对应 5 行视口；TUI 已改为按视口高度自适应
> 去掉 Composer 块 padding（先底后顶），保证控制栏、块和 footer 始终在视口
> 内。细节见 docs/e2e-evidence.md。

## 8. 风险与回退

- Alt Screen 会清屏并接管 source pane 的可视区域，但不会改变上方 Agent PTY。必须用真实 Herdr 验证鼠标坐标和退出后的终端恢复。
- 若 Herdr/Ghostty 在 Alt Screen 中仍上报非局部鼠标坐标，应先采集原始事件证据，再调整坐标方案；不得恢复无依据的 inline origin 猜测。
- textarea 动态高度可能受窄窗口折行影响，必须覆盖 40、80、120 cells 宽度。
- 修改 bottom ratio 只允许影响 source pane 高度；若其他 Agent pane 重启或 scrollback 丢失，应立即停止并回退该部分。

回退应按独立变更面执行：Alt Screen、Composer、bottom ratio 可以分别回退，不应回退或覆盖其他 v2 功能代码。
