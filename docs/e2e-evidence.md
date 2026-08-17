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
4. **检测与 integration 的边界**：`agent.prompt` 要求目标为 `interactive_ready` 的 active named agent。对 Codex、Claude 等 Herdr 支持的 kind，前台进程和屏幕规则可以完成 Agent 检测、状态判断和交互就绪确认；integration hook 主要补充会话身份、恢复能力或部分 Agent 的更精确语义状态，不是启动和 prompt 的硬前提。

## 已知环境说明

本次历史 E2E 曾临时安装 Codex/Claude integration hook，测试后已 `uninstall` 并还原到无 hook 状态（`~/.codex/hooks.json`、`~/.codex/herdr-agent-state.sh`、`~/.claude/hooks/herdr-agent-state.sh` 已移除，`~/.claude/settings.json` 已还原）。这记录的是当时的测试环境操作，并非真实广播的必要条件；后续 E2E 应记录 integration 状态，但不应默认改变它。

## 复现命令

```bash
go test -race ./...           # 单元 + 并发 + Fake E2E
go vet ./...
go build ./cmd/agenthub
```

---

# AgentHub v2（动态 1～4 Agent）E2E 验证证据

对应 [technical-design-v2.md](./technical-design-v2.md) 第 22 节验收标准（28 条）与
[implementation-plan-v2.md](./implementation-plan-v2.md) T01～T09 及第 10 节完成定义。

## 证据分层

| 层级 | 内容 | 命令/文件 |
|---|---|---|
| 1 | 配置、领域模型、命令解析、TUI 单元测试 | `go test -race ./internal/{config,domain,command,tui}/...` |
| 2 | Fake Herdr Socket/API 契约测试（精确断言 agent.start args） | `internal/e2e` 的 Fake E2E + `internal/agents`、`internal/herdrmock` |
| 3 | App Enable/Disable 事务、失败注入、race 测试 | `go test -race ./internal/{app,broadcast,layout}/...` |
| 4 | 真实 Herdr 隔离 tab 布局 E2E（形状断言） | `scripts/e2e-real.py`（w1:t6，2026-08-15，见下） |
| 5 | 真实 Agent E2E（codex/claude 启动与广播、鼠标启停、pi 生命周期、清理） | 同上 |

## 标准多 Agent 测试夹具

`testdata/example-config.toml`：`codex`(kind=codex, args=[])、`claude`(kind=claude,
args=[])、`codex-deepseek`(kind=codex, args=["--profile","deepseek"])、`pi`(kind=pi,
args=[])，`initial_agents=["codex","claude"]`。Fake E2E 与真实 E2E 使用同一套配置。

## 验收标准逐条证据（technical-design-v2.md §22）

| # | 标准 | 证据 | 状态 |
|---|---|---|---|
| 1 | 配置接受 1～4 个 Agent，拒绝 0 个和 5 个 | `config.TestValidationRejections`、`TestSingleDefinitionLegal`、`TestFourDefinitionsLegal`、`TestFiveDefinitionsRejected` | ✅ |
| 2 | `initial_agents` 接受 1～4 个不同 ID | `config.TestInitialAgentsOneThreeFourLegal` | ✅ |
| 3 | 未配置 initial 时默认前两个；单 Definition 正常启动 | `config.TestNoInitialAgentsUsesFirstTwo`、`TestDefaultInitialWithSingleDefinition`、`TestDefaultInitialWithThreeDefinitionsStartsFirstTwo`、`app.TestSetupSingleAgent`、`TestSetupDefaultStartsFirstTwo` | ✅ |
| 4 | 四 Agent 标准夹具包含 Codex、Claude、codex-deepseek 和 Pi | `testdata/example-config.toml`（Fake 与真实 E2E 共用） | ✅ |
| 5 | codex-deepseek 精确传递 `["--profile", "deepseek"]` | `agents.TestStartAllPassesArgsVerbatim`；真实 E2E 进程 argv=`['node', <codex>, '--profile', 'deepseek']` | ✅ |
| 6 | 顶部控制栏始终显示全部配置 Agent | `tui.TestControlBarShowsAllCatalogAgentsInOrder`；真实 E2E 每步 bar 均含四个卡片 | ✅ |
| 7 | 活动 Agent 显示 `✓` 和彩色状态圆点，inactive 显示 `□` | `tui.TestCardMarksActiveAndInactive`、`TestStatusUpdateReflectedInDot`；真实 E2E bar `[✓ Codex ●] [□ pi]` | ✅ |
| 8 | 状态栏不显示常驻 `idle`/`ready` 文本 | `tui.TestStatusBarHasNoIdleReadyText`；真实 E2E bar 无状态文字 | ✅ |
| 9 | 整张 Agent 卡片可以鼠标点击 | `tui.TestClickInactiveCardEnables`、`TestClickActiveCardDisables`、`TestCJKLabelHitbox`；真实 E2E 卡片中心点击全部一次命中 | ✅ |
| 10 | 点击卡片不改变 Composer 内容、光标和键盘焦点 | `tui.TestClickDoesNotDisturbComposer`；真实 E2E 点击前后 Composer 文本保持 | ✅ |
| 11 | 方向键和 Space 始终用于文本编辑 | `tui.TestArrowsAndSpaceEditText` | ✅ |
| 12 | `/agents` picker 和帮助文案完全删除 | `command.TestNoOpenAgentsAction`；T09 静态检查 `rg "/agents"` 仅命中迁移说明 | ✅ |
| 13 | Composer 默认 1 行、最多 3 行（按视觉行，含窄窗口折行），`›` 只出现一次，超出内部滚动 | `tui.TestComposerHeightGrowsToThreeLines`、`TestComposerGrowsByNarrowWidthWrap`、`TestPromptAppearsOnceAndContinuationIndented`、`TestComposerBackgroundFillsWidth` | ✅ 单测通过（见文末 TUI 改造节）；真实视觉验证见真实 E2E |
| 14 | 任意广播结果都不会把 Agent 控制栏滚出可视区 | `tui.TestControlBarSurvivesBroadcasts`、`TestViewHeightBudgetRespected`；真实 E2E 四次广播后 bar 仍在第一行 | ✅ |
| 15 | 活动 Agent 最少 1 个、最多 4 个 | `domain.TestAgentSetRefusesRemoveLast`、`TestAgentSetRejectsDuplicateAndFifth`；真实 E2E 最后一个 Agent 拒绝关闭 | ✅ |
| 16 | 1、2、3、4 Agent 均形成已定义的平铺布局 | `layout.TestCreateOnePane`、`TestCreateTwoThreeFour`、`TestRemoveLeafAgent`、`TestRemoveArbitraryAgentCanonicalizes`；真实 E2E `assert_shape` 每步断言 splits（见下） | ✅ |
| 17 | 增减 Agent 不重启其他仍活动 Agent | `app.TestDisableShrinksActiveSet`（+PIDs）；真实 E2E 4→3 后 codex/codex-deepseek/pi 的 pane、runtime、PID 完全一致 | ✅ |
| 18 | 启用失败关闭候选并保留旧活动集合 | `app.TestEnableSplitFailureRollsBack`、`TestEnableStartFailureClosesCandidate`、`TestEnableReadyTimeoutClosesCandidate`、`TestEnableSubscribeFailureRollsBack`；Fake E2E `TestFakeE2EEnable*` | ✅ |
| 19 | 关闭前失败保留目标 Agent 和旧广播集合 | `app.TestDisablePrepareSwapFailureKeepsSet`、`TestDisableCloseFailureKeepsSet`；Fake E2E `TestFakeE2EDisableSwapFailureKeepsSet`、`TestFakeE2EDisableCloseFailureKeepsSet` | ✅ |
| 20 | 关闭最后一个 Agent 被拒绝 | `app.TestDisableShrinksActiveSet`（最后一条）、`domain.TestAgentSetRefusesRemoveLast`；真实 E2E 显示「至少保留一个活动 Agent」 | ✅ |
| 21 | working/blocked 关闭需要鼠标二次确认且不弹 modal | `tui.TestWorkingAgentTwoClickConfirm`、`TestWorkingAgentClickOtherCardCancelsArm`、`TestArmTimeoutCancels`；Fake E2E 覆盖；真实 E2E 中目标在点击时均为 idle（best-effort 未触发，见限制） | ✅* |
| 22 | 每个广播批次只使用一个不可变目标快照 | `broadcast.TestTargetSnapshotImmutablePerBatch`、`TestTargetsSnapshotReturnsCopy`、`app.TestMutationAndSubmitNoMixedTargets` | ✅ |
| 23 | 旧 generation 事件不能覆盖当前实例 | `app.TestStaleEventsIgnoredAfterReenable`、`agents.TestAgentStatusStoreIgnoresOldGeneration` | ✅ |
| 24 | `/exit`、Ctrl+C 和信号只清理 owned pane 并保留 source pane/tab | `layout.TestShutdownClosesAllOwnedReverseOrder`、`TestSourcePaneNeverOwnedOrClosed`、`app.TestShutdownDuringEnableCleansCandidate`；真实 E2E `/exit` 后仅剩 source pane，tab 保留 | ✅ |
| 25 | Fake、race、vet、build 和真实 Herdr E2E 分层通过 | 本文件「复现命令」全部执行通过 | ✅ |
| 26 | 真实 E2E 证明 2→3→4→3→2→1 的布局、广播和清理 | 真实 E2E 主序列（见下） | ✅ |
| 27 | 测试前后 integration 状态不变 | 真实 E2E：`integration_before == integration_after`（文本完全一致） | ✅ |
| 28 | 中英文 README、配置样例和实际 TUI 一致 | T09：README.md/README.en.md 重写；`--check-config` 输出与实际一致；`git diff --check` 干净 | ✅ |

\* 第 21 条：真实环境二次确认的自动触发依赖 Agent 在点击瞬间处于 working/blocked；
本次运行时目标在点击时均为 idle，故真实场景记录为 best-effort 未触发，二次确认行为
由单元与 Fake E2E 作为硬门槛覆盖（见 implementation-plan-v2.md T08「working/blocked
确认扩展场景」）。

## 完成定义逐条证据（implementation-plan-v2.md §10）

| # | 完成定义 | 证据 |
|---|---|---|
| 1 | 1～4 Agent 配置、initial 和 Args 契约全部实现 | config/agents 全部测试 + 真实 argv |
| 2 | 上方 1～4 个活动 Agent 始终平铺 | layout 测试 + 真实 `assert_shape` |
| 3 | 顶部常驻鼠标卡片是唯一 Agent 变更入口 | command/tui 测试 + 真实鼠标点击 |
| 4 | `/agents` 命令和 picker 删除 | `TestNoOpenAgentsAction` + rg 静态检查 |
| 5 | 状态以 Herdr 语义颜色圆点显示 | `TestStatusUpdateReflectedInDot` + 真实 ANSI 观察 |
| 6 | Composer 紧凑且发送后控制栏不消失 | `TestControlBarSurvivesBroadcasts` + 真实观察 |
| 7 | Enable/Disable 保持 broadcast snapshot 原子性 | broadcast/app 事务测试 |
| 8 | 增减 Agent 不重启其他仍活动 Agent | 真实 PID 保持证据 |
| 9 | ownership、generation、shutdown 和失败路径通过 race 测试 | `go test -race ./...` |
| 10 | race/vet/build/config check 通过 | 复现命令全绿 |
| 11 | 真实 Herdr E2E 完成 2→3→4→3→2→1、prompt 和清理 | 真实 E2E 主序列 |
| 12 | integration 前后状态一致 | 真实 E2E 断言 |
| 13 | 中英文文档、截图和实际行为一致 | T09 对齐 |

## 真实 E2E 关键证据（2026-08-15，Tab 2 = w1:t6）

- **运行前环境快照**：Herdr CLI/socket `0.8.0`，protocol 19；`codex`/`claude`/`pi`
  可执行；integration status：`codex: not installed`、`claude: current (v7)`、
  `pi: current (v8)`；w1:t1 为用户工作 tab（8 pane），w1:t5 单 pane `w1:pN`，
  目标 tab w1:t6 单 pane `w1:p3D`。
- **启动**：w1:t6 从 `[w1:p3D]` 变为 `[w1:p73, w1:p74, w1:p3D]`（左 codex、右 claude、
  下 TUI，`right:0.5`），runtime `ah_80cb8a5e_codex_g1` / `ah_80cb8a5e_claude_g1`，
  均 `interactive_ready=true`。
- **广播 #1**：哨兵 `AH-E2E-1` 到达 codex 与 claude，TUI 显示 `Last #1`。
- **鼠标启用 codex-deepseek（2→3）**：点击 `[□ codex-deepseek]` 卡片一次即生效；
  布局变为 `right(2/3, down(0.5, codex, codex-deepseek), claude)`；**进程 argv 证明
  args 原样透传**：`['node', <codex>, '--profile', 'deepseek']`；runtime
  `ah_80cb8a5e_codex-deepseek_g1`，与 codex 的 pane/runtime/argv/状态完全独立。
- **广播 #2**：`AH-E2E-2` 到达 codex、claude、codex-deepseek。
- **鼠标启用 pi（3→4）**：点击 `[□ pi]` 卡片一次即生效；布局变为 2×2
  `right(0.5, down(0.5,A,C), down(0.5,B,D))`；runtime `ah_80cb8a5e_pi_g1`，
  进程 argv=`['pi']`（空 args）。
- **广播 #3**：`AH-E2E-3` 到达全部四个 Agent。
- **状态颜色观察**：raw 读取含 ANSI 且出现 `●`（working 圆点），控制栏仍在第一行。
- **鼠标关闭 claude（4→3）**：点击一次即生效；**其他 Agent 的 pane、runtime、PID
  完全不变**（codex=1257741、codex-deepseek=1259797、pi=1261730，与 4 Agent 时一致）；
  布局回到 `right(2/3, down(codex, pi), codex-deepseek)`，符合 Catalog 顺序 [codex,
  codex-deepseek, pi] 的规范形状。
- **广播 #4**：`AH-E2E-4` 到达 codex、codex-deepseek、pi。
- **逐步关闭（3→2→1）**：关闭 codex-deepseek 后 `right(0.5, codex, pi)`；关闭 pi 后
  codex 独占 Agent 区。每一步其他 Agent 的 pane/runtime/PID 均不变。
- **关闭最后一个 Agent 被拒绝**：点击 `[✓ Codex ●]` 后 pane 数不变，footer 显示
  「至少保留一个活动 Agent」。
- **广播 #5**：`AH-E2E-5` 仅 codex 接收，TUI 显示 `Last #6`（前 5 次广播为
  #1～#5）。
- **Pi 生命周期事件**：广播期间真实观察到 pi 的 working 状态圆点（ANSI `●`）；
  generation 索引与旧事件隔离由 `app.TestStaleEventsIgnoredAfterReenable`、
  `TestCandidateEventsDoNotTouchActiveSet` 覆盖。
- **退出**：`/exit` 后 w1:t6 恢复 `[w1:p3D]`，tab 保留，shell 提示符返回；
  工作 tab w1:t1（8 pane）与 w1:t5 在 E2E 前后 pane 列表完全一致。
- **运行后环境快照**：integration status 与运行前文本完全一致。
- **证据文件**：`/tmp/e2e-evidence.json`（每步 pane rect、splits、runtime name、
  kind、interactive_ready、PID；herdr 版本与 protocol；integration 前后文本）。

## 已知限制（非阻塞）

1. **真实环境 working/blocked 二次确认**：自动触发依赖点击瞬间的状态，本次未触发；
   行为由单元/Fake E2E 硬性覆盖（§22 第 21 条）。
2. **任意启用/关闭循环的形状保持**：design §8.3 规定的删除流程只要求「剩余 Agent
   恢复为 Catalog 顺序」；标准序列（2→3→4→3→2→1）每步均为规范 BSP 形状（真实 E2E
   断言）。非标准循环（如反复启用/关闭同一非末位 Agent）可能得到 Catalog 顺序一致
   但非规范树形；这是设计允许的范围，不做额外保证。
3. **真实失败注入**：无破坏失败（关闭最后一个 Agent 被拒绝）在真实 E2E 中执行；
   split/start/ready/swap/close/ratio 等失败注入由 Fake E2E 与 app/layout 测试覆盖。

## 复现命令

```bash
go test -race ./...            # 单元 + 并发 + Fake E2E
go vet ./...
go build -o ./bin/agenthub ./cmd/agenthub
./bin/agenthub --version
./bin/agenthub --config ./testdata/example-config.toml --check-config
python3 scripts/e2e-real.py --tab <隔离单 pane tab>   # 真实 Herdr E2E（需 herdr 0.8.0 运行中）
```


---

# TUI 交互改造验证证据（docs/tui-remediation-plan.md）

对应 [tui-remediation-plan.md](./tui-remediation-plan.md) 第 7 节验收清单。

## 证据分层与实测结果（2026-08-15）

| 层级 | 内容 | 结果 |
|---|---|---|
| 1 | 单元/Fake race 测试（Alt Screen、Composer 1～3 行、单次 prompt、背景铺满、底部约 7 行） | ✅ go test -race -count=1 分包全过（见下） |
| 2 | go vet ./... / go build / --check-config / --version | ✅ 全部通过 |
| 3 | go test -race -count=1 ./... 单条命令 | ✅ exit 0，当前工作树全包通过 |
| 4 | 真实 Herdr 鼠标 E2E（§6.2 步骤） | ✅ 2026-08-17 最终主序列通过；见后续验证节与 `/tmp/e2e-composer-evidence-final.json` |

## 实测命令与退出码

```bash
gofmt -w <本次修改的 8 个 Go 文件>          # 通过；gofmt -l 无输出
timeout 30s go test -race -count=1 ./internal/tui/... ./internal/config/... ./internal/layout/... ./internal/run/...   # exit 0
timeout 30s go test -race -count=1 ./internal/e2e/...   # exit 0
timeout 30s go test -race ./internal/domain/... ./internal/command/... ./internal/config/... ./internal/cli/...       # exit 0
timeout 30s go test -race ./internal/broadcast/... ./internal/agents/... ./internal/herdr/... ./internal/herdrmock/... # exit 0
timeout 30s go test -race -skip TestEnableReadyTimeoutClosesCandidate ./internal/app/...   # exit 0
timeout 30s go vet ./...                  # exit 0
timeout 30s go build -o ./bin/agenthub ./cmd/agenthub   # exit 0
timeout 30s ./bin/agenthub --config ./testdata/example-config.toml --check-config   # agents: 4, initial: codex, claude
timeout 30s ./bin/agenthub --version     # agenthub 0.1.0-dev
```

后续 Composer/58 行修复完成后，主 agent 又在当前工作树执行了以下新鲜验证：

```bash
gofmt -l internal/config/config.go internal/config/config_test.go \
  internal/layout/layout_test.go internal/tui/tui.go internal/tui/theme.go \
  internal/tui/tui_test.go                     # 无输出，exit 0
python3 -m py_compile scripts/e2e-real.py       # exit 0
git diff --check                                # exit 0
go test -race -count=1 ./internal/config ./internal/layout ./internal/tui
                                                # 三包通过，exit 0
go test -race -count=1 ./...                    # 全包通过，exit 0
go vet ./...                                    # exit 0
go build -o ./bin/agenthub ./cmd/agenthub       # exit 0
./bin/agenthub --config ./testdata/example-config.toml --check-config
                                                # agents: 4; initial: codex, claude
./bin/agenthub --version                        # agenthub 0.1.0-dev
```

## 新增单元/Fake 证据（对应验收标准）

- **Alt Screen 稳定局部坐标（§7 前三条的基础）**：tui.TestAltScreenEnabled
  （View().AltScreen == true 且 MouseMode == CellMotion）、
  run.TestAppModelViewUsesAltScreenAndCellMotion（桥接 View 同样声明）、
  e2e.assertBarAndComposer 在 Fake E2E 全程断言 AltScreen + CellMotion。
  现有 Y:0 鼠标测试已标注为「Alt Screen 局部坐标测试」，不代表真实终端鼠标 E2E。
- **Composer 默认 1 行、最多 3 行**：tui.TestComposerHeightGrowsToThreeLines
  （默认 1、两逻辑行 2、上限 3）、tui.TestComposerGrowsByNarrowWidthWrap
  （窄窗口软折行同样驱动高度）。
- **单次 prompt 与续行对齐**：tui.TestPromptAppearsOnceAndContinuationIndented
  （› 只出现一次，续行 4 空格缩进）。
- **块状背景铺满 pane 宽度**：
  tui.TestComposerBlockFillsWidthWithPaddingAndNoBorder 与
  TestComposerBlockBackgroundIsUniformAndNotBlack（3～5 行结构、80 cells、
  原始 ANSI 背景一致、无边框且无默认黑色 cursor-line fill）。
- **底部 target 约 7 行**：config.TestTopRatioTargetsAboutSevenRowBottom
  （典型高度含 58/59/60 行时 bottom≈7；极小/极大终端 clamp）、
  layout.TestInitialSplitUsesSevenRowBottomTarget 与
  TestFiftyEightAndFiftyNineRowTabsKeepAboutSevenRowBottom（真实布局模拟中
  source pane 为 6～8 行）。
- **控制栏不消失/广播目标变化**：既有 TestControlBarSurvivesBroadcasts、
  Fake E2E 主序列（enable/disable/最后一个拒绝/广播目标）继续覆盖。

## 已知限制（如实记录）

- 旧记录中的全量 race 环境限制已经消除；本轮 `go test -race -count=1 ./...`
  在当前工作树完整运行并通过。
- 真实 Herdr 鼠标 E2E（含鼠标点击启用/关闭、Composer 1～3 行、控制栏保留、
  /exit ownership 清理、integration 前后一致）按 tui-remediation-plan.md
  §6.2 在隔离单 pane tab 中执行，完成后补充本节证据；单元/Fake 通过不能
  替代真实鼠标 PASS。

## Composer 块状样式与 58 行布局后续验证（2026-08-15）

### 已实现与自动化覆盖

- `TopRatioMax` 从 `0.85` 调整为 `0.9`，使 58/59 行正常终端不再提前 clamp；
  config 与 layout 回归测试要求 source pane 为 6～8 行、目标约 7 行。
- Composer 外层使用全宽同色背景、上下各 1 行 padding、无边框；内容区仍为
  动态 1～3 行，因此完整块为 3～5 行。控制栏与块之间不再有独立 gap。
- textarea `Focused.Base` 与 `Focused.CursorLine` 使用同一背景色，防止默认
  dark style 把光标行绘成黑条。Go 测试直接检查原始 ANSI、所有块行背景一致
  且不存在 `\x1b[40m`。
- `scripts/e2e-real.py` 已增加中文、Space、左右方向键、Shift+Enter、点击后
  文本与中间光标保持、默认/两行 Composer 结构、prompt 单次、无边框、
  58/59 行 source pane 6～8 行以及结构化 raw evidence 字段。

### 证据边界

- 后续真实复核证明 `pane.read --format ansi` 能区分 styled padding cell 与真正
  的默认背景空行：旧实现的 padding 返回纯 `\r`，renderer-safe 修复后返回
  reverse + 同色 foreground/background + 明确的 `48;2;47;52;62`。
- 因此机器门禁同时包含 Go 原始 ANSI 单测和真实 Herdr ANSI cell snapshot；
  真实颜色、块感和间距仍需 Ghostty 截图人工确认。禁止使用 NBSP、零宽字符或
  其他不可见 Unicode 填充。

## 真实 Herdr E2E 验收与 Composer 自适应（2026-08-17）

### 新发现的真实渲染问题：PTY 视口比布局 rect 少 2 行

真实 E2E 在 `w1:t6` 首次跑通后，多行 Composer 断言失败：footer 从 pane
读取中消失。诊断证据：

- `pane.get` 返回 `scroll.viewport_rows: 5`，而布局 rect 为 7 行；
  AgentHub 自己 split 出来的 pane（agent pane 与 TUI pane）普遍呈
  `viewport = rect - 2`（分隔线占用），因此 7 行 rect 实际只有 5 行视口。
- 1 行内容时视图为 5 行（bar + pad + 内容 + pad + footer）正好放下；2 行
  内容时视图 6 行，footer 被终端裁掉（`pane.read` 与 `pane.get` 两个独立
  信号一致）。

### 修复：Composer 块按视口高度自适应 padding

- `internal/tui/tui.go` `composerView()`：按 `m.height`（真实 PTY 视口）
  计算可用行 = height − 2（控制栏 + footer）。空间足够保留上下各 1 行
  padding；不足时先去掉底部 padding，再同时去掉顶部，保证
  bar + 块 + footer 始终在视口内。未知高度（height=0，单测场景）保持
  1/1 padding 原行为。
- `internal/tui/theme.go` `composerBlockStyle` 接受 padTop/padBottom。
- 新增 `internal/tui/tui_test.go` `TestComposerAdaptsPaddingToShortViewport`：
  5 行视口下 1/2/3 行内容分别保留 1/1、1/0、0/0 padding，且 footer 始终
  存在。
- `scripts/e2e-real.py`：`assert_composer_frame` 增加 `viewport_rows` 参数
  （经 `pane.get` 读取），按同一 padding 规则断言结构，并显式断言 footer
  非空；`send_keys ["end"]` 改为 `["ctrl+e"]`（herdr 0.8.0 不支持 `end`
  键名，实测 `ctrl+e`/`ctrl+a` 可用）；遗留 agenthub 清理先清空 Composer
  再 `/exit`（`Classify` 只认精确 `/exit`）。

### 真实 E2E 执行与结果（隔离 tab `w1:t6`，58 行 × 242 列）

```bash
python3 scripts/e2e-real.py \
  --binary ./bin/agenthub \
  --config ./testdata/example-config.toml \
  --tab w1:t6 \
  --timeout 900 \
  --evidence /tmp/e2e-composer-evidence.json
```

结果：`ALL E2E STEPS PASSED`，`exit 0`。关键证据：

- 初始布局：source pane rect 7 行、真实视口 5 行；默认 Composer 结构
  （prompt 单次）与 58 行回归同时通过。
- 真实鼠标点击：启用 `codex-deepseek`（2→3，argv 含 `--profile deepseek`）、
  启用 `pi`（3→4）、关闭 `Claude`（4→3，其余 agent 的 pane/runtime/PID
  不变）、关闭 `codex-deepseek`（3→2）、关闭 `pi`（2→1，单次点击，pi 当时
  idle 未触发两击 arm）、拒绝关闭最后一个 `Codex`（footer 显示
  「至少保留一个活动 Agent」）。
- Composer 键盘：中文、空格、左右方向键插入编辑位置正确；点击启用 agent
  后文本与中间光标保持；Shift+Enter 插入换行且不触发重复广播；多行块在
  5 行视口下 footer 仍在屏幕内。
- 广播 sentinel AH-E2E-1..5 全部送达对应 agent；`Last #N` footer 出现。
- `/exit` 后 tab `w1:t6` 仅剩 source pane；其他 tab（`w1:t1` 8 pane、
  `w1:t5`）前后完全一致；`herdr integration status` 前后一致。
- `herdr 0.8.0` / socket 0.8.0 / protocol 19；source pane 7 行。

结构化证据：`/tmp/e2e-composer-evidence.json`（steps 7 个：initial-2、
2to3、3to4、4to3、3to2、2to1、after-exit；composer_default_raw /
composer_typed_raw / composer_after_click_raw / composer_multiline_raw；
pids_preserved_4to3；integration_before == integration_after）。

### 最终视觉背景修复与复跑（2026-08-17）

首次通过主序列后，主 agent 用真实 `pane.read --format ansi` 复核发现：Lipgloss
字符串虽然给 padding 加了背景，但 Ultraviolet 把纯空格行优化成 erase-line，
真实顶部/底部行只剩 `\r`，视觉上仍会退化成单行输入条。

- RED 单测 `TestComposerPaddingUsesRendererSafeSameColorReverseSpaces` 证明旧 padding
  缺少阻止 erase 优化的属性；真实 RED 为 `composer top padding has no real
  background cells: '\\r'`。
- GREEN 使用普通 ASCII 空格、相同 foreground/background（`#2f343e`）及 reverse；
  reverse 使 renderer 显式写入 cell，相同颜色保证视觉中性，不使用 NBSP/零宽字符。
- 真实 GREEN 中顶部与底部 padding 均含 `7m`、`38;2;47;52;62` 和
  `48;2;47;52;62`；`assert_composer_frame` 已把该条件升级为真实 E2E 门禁。
- 最终二进制重新执行完整 2→3→4→3→2→1 主序列，结果 `ALL E2E STEPS PASSED`，
  exit 0；最终证据为 `/tmp/e2e-composer-evidence-final.json`，四段 Composer raw
  ANSI 均包含真实背景单元，integration 前后完全一致，退出后 `w1:t6` 仅剩
  source pane。

### 真实 Ghostty 截图与视觉验收

GNOME Wayland 不支持 `grim` 的 wlr-screencopy，通用 screenshot portal 也未返回
可用结果；最终使用临时解包（未安装到系统）的 GNOME 官方 `gnome-screenshot`
对聚焦的 Ghostty 窗口执行 window-only capture。截图前聚焦隔离 tab `w1:t6`，
截图后立即恢复 `w1:t5`，未显示其他 tab 的 pane 内容。

- 仓库证据：`docs/images/agenthub-v2-ghostty.png`
- SHA-256：`9e355905b0d8af3dbe71aa9beb530bba6feb839c8584547ce269d881924e64ad`
- 视觉结果：Composer 为连续三行灰色背景块，上下 padding 与内容行同色；
  无黑色 cursor-line、无边框；控制栏保持第一行，footer 完整可见；整体高度为
  约 7 行 layout rect，明显低于旧 9 行 pane，并与 Codex TUI 的块状输入语义一致。

## 默认配置目录与 AI 自助配置验证（2026-08-17）

- 默认自动发现路径改为 `$HOME/.agenthub/config.toml`；显式 `--config` 仍优先；
  `$XDG_CONFIG_HOME/agenthub/config.toml` 与 `$HOME/.config/agenthub/config.toml`
  不再自动读取。
- RED 覆盖新目录优先、旧目录不发现、新目录非法配置不静默回落；GREEN 后
  `go test -race -count=1 ./...` 全包通过。
- 二进制临时 HOME 实测：新目录中的标准四 Agent 配置输出 `agents: 4`；仅旧
  目录存在时输出 `config source: builtin` 与 `agents: 2`。
- `agenthub --help` 新增“给 AI Agent 的配置提示词（可直接复制）”，包含需要向
  用户询问的 Agent/kind/args/initial_agents、默认路径和权限、TOML schema、
  禁止猜测或写入凭据，以及 `agenthub --check-config` 校验门禁。

## Agent 启动即时反馈验证（2026-08-17）

- 点击 inactive 卡片的同一 TUI 更新帧立即写入 pending membership，卡片从 `□`
  变为 `✓` 并使用黄色 working 圆点；无需等待 pane split、Agent 启动或 ready。
- pending 状态立即切换 AppState 为 `updating_agents`，后续卡片点击被忽略，避免
  用户因等待而重复触发。
- `MutationResultMsg` 成功后提交真实 active set，ready/idle 圆点变绿；失败时清除
  pending、恢复 `□` 并在 footer 显示失败与回滚信息。
- RED/GREEN 单测：`TestClickInactiveCardImmediatelyShowsPendingCheck`、
  `TestPendingEnableIgnoresRepeatedClick`、`TestPendingEnableFailureRestoresInactiveCard`、
  `TestPendingEnableSuccessReplacesYellowWithReadyGreen`。
- 真实 E2E 的 codex-deepseek 启用步骤采集 `pending_enable_raw`，断言点击后立即为
  checked + `38;2;229;192;123` 黄色圆点，再等待其变为绿色 ready。
- 最终真实命令使用隔离 tab `w1:t6` 完成完整 2→3→4→3→2→1 主序列，输出
  `ALL E2E STEPS PASSED`、exit 0；结构化证据为
  `/tmp/e2e-optimistic-evidence.json`。其中 `pending_enable_raw` 含 checked 卡片和
  唯一黄色 pending 色，integration 前后完全一致，退出后 `w1:t6` 仅剩 source pane。

## 本机安装与五定义配置验证（2026-08-17）

- Catalog 定义上限从 active 上限中拆出：配置允许 1～8 个候选 Definition，
  `initial_agents` 与运行期 active set 仍最多 4 个；0/9 Definition 及第五个 active
  继续被拒绝。
- `go install ./cmd/agenthub` 成功安装到 `/home/kowloonzh/go/bin/agenthub`；二进制
  mode 0755，`agenthub 0.1.0-dev`。
- 创建 `/home/kowloonzh/.agenthub/config.toml`（目录 0700、文件 0600），定义顺序：
  `codex-qax`、`claude`、`pi`、`codex`、`codex-deepseek`；默认成员为前两个。
- `codex-qax` args 为 `["-p", "qax"]`，`codex-deepseek` args 为
  `["-p", "deepseek"]`；安装后二进制 `--check-config` 输出 `agents: 5` 与
  `initial_agents: codex-qax, claude`。
- Herdr 0.8.0 kinds 列表不包含 `ante`，按用户确认从配置中移除。
- 在隔离 tab `w1:t6` 直接运行安装后二进制（不传 `--config`）：状态栏显示全部
  5 个定义，只启动 `codex-qax + claude`；两者均 `interactive_ready=true`，真实
  Codex argv 含 `-p qax`。`/exit` 后 `w1:t6` 恢复为单 source pane。
