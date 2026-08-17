# AgentHub v2 技术方案

## 1. 文档状态

- 状态：已确认，作为 v2 实现基线
- 项目目录：`/home/kowloonzh/workspace/go/agenthub`
- 依赖基线：AgentHub v1、Herdr 0.8.0、Socket Protocol 19
- 配套计划：[AgentHub v2 实施方案](./implementation-plan-v2.md)
- 上一版本：[AgentHub v1 技术方案](./technical-design.md)

本方案取代此前“固定两个 Slot + `/agents` 弹出选择器”的 v2 草案。v1 已确认的单二进制、单 pane 启动前提、底部 TUI、FIFO 广播、ownership-aware 清理等边界继续有效；v2 重新定义 Agent 配置、活动集合、动态布局和 TUI 交互。

## 2. 产品目标

v2 允许用户在 `config.toml` 中定义 1～8 个候选 Agent，每个 Agent 可以设置独立的 Herdr `kind` 和启动参数。用户在 AgentHub 底部 TUI 的常驻控制栏中直接点击 Agent 卡片，动态启用或关闭 Agent，同时活动最多 4 个：

- 同时活动的 Agent 最少 1 个、最多 4 个
- 所有活动 Agent 始终显示在上方真实 Herdr pane 中
- 所有配置 Agent 始终显示在底部控制栏中
- 已启用 Agent 加入广播目标，未启用 Agent 不运行且不接收广播
- 增减 Agent 时保留其他仍活动 Agent 的进程、PTY、滚屏和对话上下文
- `/agents` 命令和弹出选择面板全部删除
- 输入区域采用紧凑的 Codex TUI 风格 Composer

最终产品模型为：

~~~text
Agent Catalog（1～8 个定义）
              │
              ▼
Active Set（1～4 个运行实例）
              │
              ├──► Herdr pane A
              ├──► Herdr pane B
              ├──► Herdr pane C
              └──► Herdr pane D

所有活动实例构成当前广播目标快照。
~~~

## 3. 已确认的产品决策

### 3.1 Agent 数量

- 配置文件必须包含 1～8 个 `[[agents]]`
- 同一个 Agent Definition 最多只能有一个活动实例
- 活动 Agent 数量必须保持在 1～4
- 未配置 `initial_agents` 时：
  - 只有一个 Definition：启动该 Agent
  - 有两个及以上 Definition：默认启动前两个，保持 v1 行为
- `initial_agents` 可以包含 1～4 个不同且已定义的 ID
- Agent 的显示和布局顺序始终采用 Catalog 中的定义顺序；`initial_agents` 只决定初始成员，不重新定义顺序

### 3.2 唯一切换入口

- Agent 控制栏始终显示在 TUI 第一行
- 整个 Agent 卡片都是鼠标点击区域
- 点击未启用卡片：启动 Agent 并加入广播
- 点击已启用卡片：关闭 Agent 并移出广播
- 不提供 `←→`、`Space`、F2 等 Agent 选择快捷键
- 所有键盘输入继续交给 Composer，避免影响光标移动和空格输入
- `/agents` 不再是本地命令，也不再出现在帮助信息中

### 3.3 状态展示

卡片使用复选框表达活动成员关系，使用彩色圆点表达 Herdr Agent 状态：

~~~text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]
~~~

- `✓`：已启用并属于广播目标
- `□`：未启用
- 圆点颜色：`idle`、`working`、`blocked`、`done`、`unknown`、`unavailable` 的语义颜色
- 正常状态不显示 `idle`、`ready` 等文本
- `starting`、`stopping`、`error` 等过渡或错误状态允许显示短文本
- 颜色映射集中在一个 theme/style 模块中，不把 ANSI 序列散落在业务代码

Herdr 状态语义仍以 `idle`、`working`、`blocked`、`done` 和 `unknown` 为准；AgentHub 只改变展示，不重新解释状态。

### 3.4 自定义边界

“自定义 Agent”表示选择 Herdr 支持的 `kind` 并传入该 kind 的 argv 参数。v2 不支持任意 executable：

~~~toml
command = "/path/to/custom-agent" # v2 不支持
~~~

AgentHub 不通过 shell 解释参数，也不负责补充 Herdr 未支持的进程检测、屏幕状态、`interactive_ready` 或 prompt 能力。

## 4. 范围

### 4.1 包含

- TOML 用户配置文件
- 1～8 个 Agent Definition
- 每个 Agent 独立的 `id`、`label`、`kind`、`args` 和 timeout
- 1～4 个动态活动 Agent
- 内置 Codex + Claude 默认配置
- 显式配置路径、自动发现和 `--check-config`
- 动态 Herdr pane 创建、重排、关闭和 ownership 管理
- 顶部常驻 Agent 鼠标控制栏
- 无边框、带背景色的紧凑 Composer
- 彩色状态圆点
- 动态广播目标与变更屏障
- 启用失败回滚
- 关闭 working/blocked Agent 的鼠标二次确认
- Args 作为 argv 数组原样传给 Herdr
- 无配置场景向后兼容

### 4.2 不包含

- 超过 4 个配置或活动 Agent
- `/agents` 命令和选择面板
- Agent 选择键盘快捷键
- 任意 executable 或 shell command
- Agent 参数的 shell 解析、变量替换或通配符展开
- Agent 专属环境变量、cwd 或 worktree
- 热重载配置文件
- 把运行期启用状态写回 `config.toml`
- 会话挂起、恢复或 Agent 进程池
- 自动选择“最佳 Agent”
- 跨 Agent 对话历史迁移
- 图片附件广播；Composer 中的图片 token 不是本版本能力

## 5. 术语与身份模型

### 5.1 Agent Definition

配置文件中的静态定义，只描述如何启动，不表示进程已经运行：

~~~go
type AgentDefinition struct {
    ID      string
    Label   string
    Kind    string
    Args    []string
    Timeout time.Duration
}
~~~

### 5.2 Agent Catalog

Catalog 是 1～8 个 Definition 的有序集合：

~~~go
type Catalog struct {
    Definitions []AgentDefinition
    byID        map[string]int
}
~~~

Catalog 顺序用于：

- 默认选择初始前两个 Agent
- 控制栏卡片顺序
- 活动 pane 的规范空间顺序
- 广播结果的展示顺序

### 5.3 Active Agent

`ActiveAgent` 表示一个当前运行实例，不再使用固定左右 Slot：

~~~go
type ActiveAgent struct {
    Definition  AgentDefinition
    RuntimeName string
    PaneID      string
    Status      AgentStatus
    Generation  uint64
}
~~~

核心不变量：

- `Definition.ID` 是稳定业务身份
- `PaneID` 是当前 Herdr pane 身份
- `RuntimeName` 是当前 Herdr Agent 身份
- `Generation` 区分同一 Definition 多次启用产生的实例
- `kind` 不是身份；`codex` 和 `codex-deepseek` 可以同时运行相同 kind
- 活动集合以 Definition ID 去重，并按 Catalog 顺序输出

### 5.4 Runtime Name

每次启动生成新的名称：

~~~text
ah_<runid>_<agent-token>_g1
ah_<runid>_<agent-token>_g2
~~~

`agent-token` 是 Definition ID 的安全短哈希或受限 ASCII token。名称不得依赖当前空间位置，因为 Agent 可以在重排后移动到另一个矩形。

## 6. 配置设计

### 6.1 标准配置

以下配置同时作为标准多 Agent 测试夹具：

~~~toml
version = 1

# 可选；允许 1～4 个不同 ID。
# 不填写时，一个定义启动一个，两个及以上定义默认启动前两个。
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
~~~

`version = 1` 是配置 schema 版本，与产品 v2 独立。

### 6.2 配置路径与优先级

从高到低：

1. `agenthub --config /absolute/or/relative/config.toml`
2. `$HOME/.agenthub/config.toml`
3. 内置默认配置

规则：

- `--config` 文件不存在时直接失败
- 自动发现文件不存在时使用内置默认值
- 文件存在但解析或校验失败时直接失败，不静默回退
- `--help` 内置可直接交给 AI Agent 的配置提示词，包含默认路径、schema、
  询问项、凭据安全和 `--check-config` 门禁，使单独拿到二进制的 Agent 也能配置
- 配置整份替换，不与内置 Agent 字段级合并
- 不自动加载仓库中的 `.agenthub.toml`

内置配置仍为 Codex + Claude，二者默认同时启动。

### 6.3 校验

配置在连接 Herdr 和修改布局之前完成严格校验：

- schema `version` 必须为 1
- `agents` 数量必须为 1～8
- `id` 非空、唯一，并匹配 `[a-zA-Z0-9][a-zA-Z0-9_-]*`
- `label` 为空时使用 `id`
- `kind` 非空；Herdr 在 `agent.start` 时权威判断是否支持
- `args` 是字符串数组
- `initial_agents` 为空或包含 1～4 个不同、已定义的 ID
- timeout 在 1～300 秒之间
- 未知字段直接报错
- 参数数量、单个长度和总字节数有上限

Args 原样传输：

- 不经过 shell
- 不处理引号
- 不展开 `$HOME` 或 `~`
- 不解析管道、重定向、`&&` 或通配符

### 6.4 配置检查

~~~text
agenthub --config <path> --check-config
~~~

成功时输出配置来源、Definition 数量和初始活动 ID；失败时输出字段级错误并非零退出。该命令不要求在 Herdr 中运行，也不得修改 pane。

## 7. CLI 与输入分类

CLI 保持：

~~~text
agenthub
agenthub --config <path>
agenthub --config <path> --check-config
agenthub --version
agenthub --help
~~~

Composer 提交内容按以下顺序分类：

1. `strings.TrimSpace(text) == "/exit"`：退出
2. 纯空白：忽略
3. 其他内容：广播

`/agents` 不再有本地语义；若用户把它作为文本提交，它与其他未知 slash 文本一样进入普通广播。README 和帮助信息必须删除该命令，避免误用。

## 8. 动态 pane 布局

### 8.1 总体布局

底部 source pane 始终运行 AgentHub TUI；上方是 1～4 个 Agent pane：

~~~text
┌─────────────────────────────────────────────────────┐
│                  Agent pane area                    │
├─────────────────────────────────────────────────────┤
│ AgentHub control bar + compact Composer             │
└─────────────────────────────────────────────────────┘
~~~

底部目标高度固定为约 7 行（split ratio 取整后实际约 6～8 行）；极小终端最低保留完整控制栏、Composer 和 footer，不允许渲染内容把第一行滚出可视区。

### 8.2 规范 BSP 形状

活动 Agent 按 Catalog 顺序记为 A、B、C、D：

~~~text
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
~~~

三 Agent 布局中左列宽约 2/3，A/C 各占半高，B 占右侧全高，使三个 pane 面积接近。

对应 Agent area 树：

~~~text
N=1: A
N=2: right(0.5, A, B)
N=3: right(2/3, down(0.5, A, C), B)
N=4: right(0.5, down(0.5, A, C), down(0.5, B, D))
~~~

### 8.3 保留运行进程的布局操作

Herdr `layout.apply` 不用于活动布局变更。Herdr 0.8.0 的契约是创建替换 tab，并且不保留 live PTY、scrollback 或运行进程，因此与“保留其他 Agent 会话”冲突。

v2 只使用能够保留现有 pane 的原语：

- `pane.split`：创建新 pane
- `pane.swap`：交换现有 pane 的空间位置，保留 pane ID 和运行进程
- `pane.close`：关闭目标 pane
- `layout.set_split_ratio`：调整现有 BSP 比例
- `pane.layout` / snapshot：读取权威布局

从 N 增加到 N+1：

- 1→2：对 A `split right` 创建 B
- 2→3：对 A `split down` 创建 C，然后设置根横向比例约 2/3
- 3→4：对 B `split down` 创建 D，然后设置根横向比例为 1/2

从 N 减少到 N-1：

1. 把要关闭的 Agent 通过 `pane.swap` 移到规范可删除叶子
2. 关闭该 pane
3. BSP 自动折叠父节点
4. 通过 `pane.swap` 把剩余 Agent 恢复为 Catalog 顺序
5. 调整剩余 split ratio

规范可删除叶子：

- 4→3：D / 右下
- 3→2：C / 左下
- 2→1：B / 右侧

### 8.4 Ownership

~~~go
type PaneOwnership struct {
    SourcePaneID string
    OwnedPaneIDs []string
}
~~~

- 每个成功创建的 pane 立即加入 ownership
- 每个确认关闭的 pane 从 ownership 移除
- source pane 永不加入 ownership
- 正在启动但尚未提交的候选 pane 也属于 ownership
- `/exit`、Ctrl+C 和信号退出只关闭 owned panes
- 不关闭 tab，不停止 Herdr server，不触碰其他 workspace

## 9. 常驻 Agent 控制栏

### 9.1 渲染

~~~text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]
~~~

- 始终单行显示
- 按 Catalog 顺序显示全部 1～8 个 Definition
- 长 label 按终端显示宽度截断，不换行
- 每张卡片记录去除 ANSI 后的屏幕坐标 hitbox
- 整张卡片可点击
- inactive 卡片不显示状态圆点
- active 卡片显示彩色状态圆点
- 启用点击立即显示 `✓` 与黄色 working/pending 圆点；ready 后转为绿色 idle
  圆点，失败恢复 `□`；pending 期间拒绝所有重复卡片点击

### 9.2 鼠标行为

Bubble Tea View 启用 Alt Screen（`tea.View.AltScreen`）并从 source pane 的 (0,0) 开始渲染，同时启用 cell-motion mouse mode；鼠标消息坐标即 View 局部坐标，控制栏卡片行固定为 Y==0。只处理左键点击：

- 点击卡片不会清空 Composer
- 点击后 Composer 仍保持焦点和原光标位置
- 点击卡片之外的区域不触发 Agent 变更
- 键盘方向键、Space 和普通字符全部交给 Composer
- 小终端、宽字符 label 和 ANSI style 下 hitbox 必须使用 cell width 计算
- mutation pending 状态在原始鼠标事件中同步写入 TUI model，不能等待 pane
  split/start/ready 完成后才反馈

### 9.3 关闭确认

- `idle`、`done`、`unknown` 或 `unavailable`：单击直接请求关闭
- `working` 或 `blocked`：第一次点击只进入 3 秒的 armed 状态
- footer 显示“再次点击 <label> 关闭”
- 3 秒内再次点击同一卡片才执行关闭
- 点击其他卡片或超时自动取消
- 不弹出 modal，不夺走 Composer 键盘焦点
- 尝试关闭最后一个活动 Agent 时拒绝操作并显示短错误

## 10. 紧凑 Composer

### 10.1 视觉

Composer 采用 Codex TUI 风格：无边框、整块背景色、左侧提示符：

~~~text
AgentHub  [✓ Codex ●]  [✓ Claude ●]  [□ codex-deepseek]  [□ pi]

  › 输入消息

Enter 发送  Shift+Enter 换行  /exit 退出
~~~

- 不渲染上下水平分隔线
- 背景色略亮于 pane 背景
- 空间足够时，Composer 外层在内容上、下各保留一行同色背景留白；默认块为
  3 行，三条内容视觉行时块为 5 行
- 约 7 行 layout rect 在真实 Herdr 中对应约 5 行 PTY 视口；内容增长时先去掉
  底部、再去掉顶部留白，优先保证控制栏、内容和 footer 可见
- 控制栏与 Composer 之间不再插入独立空行，视觉间距由块内顶部留白提供
- `›` 和光标使用 accent 色
- placeholder 使用低亮度文本
- 默认 1 行；空输入或单视觉行为 1 行，内容（含窄窗口折行）增加到 2、3 行，最多 3 行，超出内部滚动
- 超过 3 行后 Composer 内部滚动，不继续增高
- `›` 只出现在第一条视觉行，续行使用等宽空白对齐（prompt 固定 4 cells）
- Enter 发送，Shift+Enter 换行
- 本版本不实现 Codex 图片附件能力

### 10.2 固定高度预算

TUI 根据 `WindowSizeMsg.Height` 计算每个区域，不允许通过 append 新行改变总高度：

~~~text
Agent 控制栏        1 行
Composer 背景块      1～5 行（内容 1～3 行；空间足够时上下留白各 1 行）
footer              1 行
~~~

`Last #N` 结果与帮助信息共用 footer；结果出现时替换或截断 footer 的右侧内容，不能新增一行。发送任意次数后，Agent 控制栏必须仍在第一行。

textarea 的 `Focused.Base` 和 `Focused.CursorLine` 必须使用同一个 Composer
背景色，避免 Bubbles 默认 dark style 把光标所在行绘制成黑条。padding 使用
普通 ASCII 空格，并设置相同前景/背景色和 reverse 属性；reverse 阻止终端渲染器
把整行优化成 erase-line，相同颜色使 reverse 在视觉上保持中性。单元测试和真实
Herdr ANSI cell snapshot 都必须证明 padding 背景存在；截图仍用于最终主观视觉确认。

最终真实视觉基线见 `docs/images/agenthub-v2-ghostty.png`。

## 11. 启动流程

~~~text
解析 CLI 和严格校验配置
          │
          ▼
连接 Herdr + v1 preflight
          │
          ▼
解析初始 Active Set（1～4）
          │
          ▼
创建第一个 Agent pane + 底部 source TUI
          │
          ▼
按规范 BSP 逐个 split 其余初始 pane
          │
          ▼
为所有 pane 建立 ownership 和事件订阅
          │
          ▼
并发 agent.start(kind, args, pane)
          │
          ▼
全部 interactive_ready
          │
          ▼
安装动态广播目标并启动 TUI
~~~

任一初始 Agent 启动失败时，关闭本次创建的所有 owned pane、恢复 source pane 并非零退出。

## 12. Herdr 启动参数

~~~go
type StartAgentRequest struct {
    Name      string
    Kind      string
    PaneID    string
    Args      []string
    TimeoutMS *int64
}
~~~

传递链：

~~~text
AgentDefinition.Args
        ▼
agents.StartSpec.Args
        ▼
herdr.StartAgentRequest.Args
        ▼
agent.start JSON params
~~~

每层做防御性 slice copy，不拼接 shell 字符串，不记录包含秘密的完整参数。

## 13. 运行期启用事务

假设当前活动数 N<4，要启用 Definition D：

1. 获取唯一 membership mutation 锁
2. 进入 `updating_agents` 状态
3. broadcaster 停止接受新消息并 drain 已接受批次
4. 按 N→N+1 规范位置执行 `pane.split`
5. 新 pane 立即加入 ownership 和事件索引
6. 为 D 生成新 generation 与 runtime name
7. 订阅候选 pane 事件
8. `agent.start(kind, args)` 并等待 `interactive_ready`
9. 按 Catalog 顺序执行必要的 `pane.swap`
10. 调整 split ratio
11. 原子提交 Active Set、事件索引和广播目标
12. 恢复广播和 Composer

失败处理：

| 失败点 | 行为 |
|---|---|
| drain 超时 | 无布局修改，恢复旧目标 |
| split 失败 | 活动集合不变 |
| subscribe/start/ready 失败 | 关闭候选，恢复旧比例和旧目标 |
| swap/ratio 失败 | 尝试恢复旧布局并关闭候选；旧活动集合不变 |
| 候选关闭也失败 | 保留 ownership，进入 degraded error，退出时重试清理 |

候选提交前收到的状态事件只能更新候选缓存，不能覆盖当前 Active Set。

## 14. 运行期关闭事务

假设当前活动数 N>1，要关闭 Definition D：

1. TUI 完成必要的 working/blocked 二次点击确认
2. 获取 membership mutation 锁
3. 进入 `updating_agents`
4. broadcaster 停止接受并 drain
5. 计算规范可删除叶子和 swap 计划
6. 把 D 移动到可删除叶子
7. 调用 `pane.close`
8. 关闭成功后从 ownership、Active Set 和事件索引移除 D
9. 对剩余 pane 执行 Catalog 顺序规范化和 ratio 调整
10. 原子安装剩余广播目标
11. 恢复广播和 Composer

关闭前失败必须保留 D：

- swap 失败：不关闭，恢复原布局和旧目标
- close 失败：尝试 swap 回原位置，保留旧活动集合和旧目标

关闭成功后 Agent 已不可恢复。如果后续规范化失败：

- 广播目标必须立即排除已关闭实例
- 剩余 pane 继续可用
- 状态进入 degraded 并给出可操作错误
- 不得把已经关闭的 runtime name 重新加入目标

## 15. 广播一致性

广播仍保持批次 FIFO：

- 每个提交批次捕获不可变的 Active Set target snapshot
- 同一批内并发向 1～4 个 Agent 提交 prompt
- 下一批必须等上一批全部完成
- Agent 变更前停止接受并 drain
- 变更提交后，新批次只能看到完整的新目标集合
- 不允许同一批混合变更前后的目标
- 单目标失败不回滚其他目标，也不自动重试

`TargetResult` 使用 `AgentID` 和 `RuntimeName`，不再依赖 Slot：

~~~go
type TargetResult struct {
    AgentID     string
    RuntimeName string
    OK          bool
    ErrCode     string
    ErrMsg      string
}
~~~

## 16. 状态与事件

事件索引：

~~~go
type instanceRef struct {
    AgentID    string
    Generation uint64
}

paneID      -> instanceRef
runtimeName -> instanceRef
~~~

应用事件前必须验证：

1. pane/runtime name 仍在索引中
2. Agent ID 仍属于 Active Set 或当前候选
3. generation 与当前实例一致

旧 pane 延迟事件、已关闭实例事件和失败候选事件不得覆盖新实例状态。

TUI 只展示语义颜色；错误详情、启动进度和 degraded 状态通过 footer 短消息展示。

## 17. TUI 与 App 状态

建议状态机：

~~~text
preflight
  -> layout_creating
  -> agents_starting
  -> ready

ready <-> broadcasting
ready -> updating_agents -> ready
updating_agents -> degraded

任意非终态 -> closing -> exited
任意启动致命错误 -> error
~~~

`ready` 不作为常驻文字展示；它只控制内部行为。`updating_agents` 期间：

- Composer 暂停发送
- 目标卡片显示进度
- 其他卡片拒绝新变更
- `/exit`、Ctrl+C 和系统信号仍能触发 ownership-aware shutdown

## 18. 错误展示

footer 使用短、可操作且不会增加行数的消息：

~~~text
Pi 启动失败：agent_start_timeout；原 Agent 未变
至少保留一个活动 Agent
Claude 正在工作；再次点击以关闭
布局规范化失败；剩余 Agent 仍可用
Last #4  Codex ✓  Claude ✗ agent_prompt_stalled
~~~

日志可记录错误码、Agent ID、pane ID、runtime name、阶段和耗时；默认不记录 prompt 正文、凭据或完整敏感 Args。

## 19. 安全边界

- 只允许从 Herdr 中唯一 source pane 启动
- 配置错误发生在 Herdr 写操作之前
- 只关闭 ownership 中的 pane
- source pane 永不关闭
- 不关闭当前 tab 或 workspace
- 不执行 `herdr server stop`
- 不安装、卸载或升级 integration hook
- 鼠标点击必须命中当前渲染帧的 Agent hitbox
- 异步结果必须携带 Agent ID + generation，防止旧点击或旧事件提交
- shutdown 与 membership mutation 串行化

## 20. 向后兼容

兼容项：

- 无配置仍启动 Codex + Claude
- `--config`、XDG 和内置配置优先级保持
- Enter 发送、Shift+Enter 换行
- `/exit` 与 Ctrl+C 清理 owned pane
- `/exit anything` 仍作为普通广播
- FIFO 和部分 prompt 失败语义保持

有意变化：

- 自定义配置可只包含一个 Agent
- 自定义配置最多包含八个候选 Agent，同时活动最多四个
- 活动数量从固定 2 改为 1～4
- `initial_agents` 从恰好两个改为 1～4 个
- `/agents` 及 picker 删除
- `/agents` 文本不再保留本地命令语义
- 状态栏改为复选框和彩色圆点
- 底部 TUI 更矮且不再因为结果行增长

## 21. 代码结构调整

| 包 | 主要变化 |
|---|---|
| `internal/config` | 1～8 Definition、1～4 initial members、默认前两个 |
| `internal/domain` | `AgentSlot` 改为 `ActiveAgent`，动态集合与 generation |
| `internal/layout` | 1～4 BSP、split/swap/close/ratio、规范删除叶子 |
| `internal/agents` | 通用 ID runtime name、Args 透传 |
| `internal/broadcast` | 动态 1～4 target snapshot，无 Slot |
| `internal/app` | `EnableAgent` / `DisableAgent` 事务与动态事件索引 |
| `internal/tui` | 常驻 mouse cards、状态颜色、紧凑 Composer、固定高度 |
| `internal/run` | mouse mode、动态消息桥接 |
| `internal/command` | 删除 `OpenAgents`，只保留 exit/ignore/broadcast |
| `internal/e2e` | 1→2→3→4→3→1 动态场景和失败注入 |

旧的 `agent_picker.go`、固定 `[2]AgentSlot`、`SwitchAgent(slot, id)` 和对应测试必须删除或重构，不能在新模型旁边保留第二套生命周期。

## 22. 验收标准

1. 配置接受 1～8 个 Agent，拒绝 0 个和 9 个；同时活动仍最多 4 个
2. `initial_agents` 接受 1～4 个不同 ID
3. 未配置 initial 时保持默认前两个；单 Definition 正常启动
4. 四 Agent 标准夹具包含 Codex、Claude、codex-deepseek 和 Pi
5. codex-deepseek 精确传递 `["--profile", "deepseek"]`
6. 顶部控制栏始终显示全部配置 Agent
7. 活动 Agent 显示 `✓` 和彩色状态圆点，inactive 显示 `□`
8. 状态栏不显示常驻 `idle` 或 `ready` 文本
9. 整张 Agent 卡片可以鼠标点击（Alt Screen 局部坐标，卡片行固定 Y==0）
10. 点击卡片不改变 Composer 内容、光标和键盘焦点
11. 方向键和 Space 始终用于文本编辑
12. `/agents` picker 和帮助文案完全删除
13. Composer 默认 1 行、最多 3 行（按视觉行，含窄窗口折行），`›` 只出现一次，超出内部滚动
14. 任意广播结果都不会把 Agent 控制栏滚出可视区
15. 活动 Agent 最少 1 个、最多 4 个
16. 1、2、3、4 Agent 均形成已定义的平铺布局
17. 增减 Agent 不重启其他仍活动 Agent
18. 启用失败关闭候选并保留旧活动集合
19. 关闭前失败保留目标 Agent 和旧广播集合
20. 关闭最后一个 Agent 被拒绝
21. working/blocked 关闭需要鼠标二次确认且不弹 modal
22. 每个广播批次只使用一个不可变目标快照
23. 旧 generation 事件不能覆盖当前实例
24. `/exit`、Ctrl+C 和信号只清理 owned pane 并保留 source pane/tab
25. Fake、race、vet、build 和真实 Herdr E2E 分层通过
26. 真实 E2E 证明 2→3→4→3→2→1 的布局、广播和清理
27. 测试前后 integration 状态不变
28. 中英文 README、配置样例和实际 TUI 一致
