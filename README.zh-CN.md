<p align="center">
  <img src="https://raw.githubusercontent.com/Autsunset/cpa-quota-estimator/main/logo.png" alt="CPA Quota Estimator 图标" width="160" height="160">
</p>

# CPA Quota Estimator

<p align="center">
  <a href="https://github.com/Autsunset/cpa-quota-estimator/blob/main/README.md"><kbd>English</kbd></a>
  <a href="https://github.com/Autsunset/cpa-quota-estimator/blob/main/README.zh-CN.md"><kbd>简体中文</kbd></a>
</p>

[![CI](https://github.com/Autsunset/cpa-quota-estimator/actions/workflows/ci.yml/badge.svg)](https://github.com/Autsunset/cpa-quota-estimator/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Autsunset/cpa-quota-estimator)](https://github.com/Autsunset/cpa-quota-estimator/releases)
[![License](https://img.shields.io/github/license/Autsunset/cpa-quota-estimator)](LICENSE)

一个面向 Codex 的原生 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI)（CPA）额度观测与容量预测插件。它被动记录真实流经 CPA 的请求，在权限允许时把已配置的 OAuth 凭证与已有采样账号合并到同一张运营概览中，独立识别 5 小时额度、周额度与 Spark 额度，并把额度百分比变化换算为 Token 容量与所选计价口径下的等价值。

仪表盘重点回答原始额度百分比无法直接回答的问题：**哪个账号最接近耗尽？大约什么时候用完？按当前请求结构，剩余额度还能完成多少工作？之前各次重置和自然月分别发生了什么？**

> 插件不会发送探测请求或模型请求，也不会额外消耗额度。OpenAI 没有公布 Codex 各额度窗口对应的固定 Token 容量；页面中的 Token、USD 与 Credits 均为根据真实请求推算的负载等效估计，并非官方套餐标称值。

<p align="center">
  <img src="https://raw.githubusercontent.com/Autsunset/cpa-quota-estimator/main/docs/images/dashboard-zh.png" alt="额度容量预测单账号详情仪表盘（简体中文）" width="720">
</p>

## 一眼看懂

- **全部账号集中查看：** 在权限允许时合并已有采样账号与 CPA 中配置的 Codex OAuth 清单，同时展示等待首次采样、已停用和当前不可用的凭证；表格支持逐列筛选、类型感知排序、列宽持久化和键盘操作。
- **适合日常使用的账号工作台：** 搜索或对比账号，打开当前额度和耗尽预测，再切换用量、模型计价、历史与设置，始终保留账号上下文。账号列表按剩余额度与风险排列；零样本账号会说明下一步，不会误显示其他账号的预测。
- **更快加载：** 优先显示当前账号的额度与曲线，再加载账号对比、月度报告、用量和校准详情；历史查询使用针对性索引，避免按周期计算时反复扫描整个账号。
- **额度口径彼此独立：** 对 Codex 主额度和 `gpt-5.3-codex-spark` 都会自动把检测到的 5 小时 Primary 与周 Secondary 分开计算，同时让全部 Spark 用量始终使用完全独立的额度账本。
- **隔离图片额度池：** 已确认独立的图片生成额度及用量不会进入主额度曲线、账本、标定和预测，原始请求记录仍完整保留。
- **手机访问：**默认打开所选账号概览，五个导航页签同时可见，操作按钮适合触控；图表按屏幕宽度绘制，模型价格、用量和权重改为带字段标签的卡片，历史表格在自身面板内横向滚动。
- **把百分比换成可用容量：** 估计完整周期和剩余额度对应的 Token 与计价值，支持官方 API 美元价、Codex Credits 或自定义美元价，并提供不确定性区间与置信度。
- **直接给出消耗判断：** 将实际用量与可持续基准、累计平均速率和近期速率对比，预测耗尽时间，并判断额度能否坚持到重置。
- **重置后历史仍然保留：** 保存已确认周期、跨周期曲线、自然月汇总、额度消耗当量、重置次数与重置时未使用额度。
- **被动、私有、无额外消耗：** 不额外调用上游，不保存提示词或响应正文，保留的用量元数据写入本地 SQLite 数据库。

## 详细功能

- 提供全部账号额度概览，集中展示当前剩余额度、重置状态、请求数、Token、计价值、完整周期容量、置信度和消耗预测；检测到双额度时，同一行会同时显示 5 小时与周额度，点击已有样本的账号即可进入原有详细预测。
- 监听 CPA 原生 `usage.handle` 事件，不发送探测请求，也不会额外消耗额度。
- 区分账号整体额度观测与仅经 CPA 的用量，并按账号持久化采集范围。默认保留现有估算并明确标注“假设全部用量经过 CPA”；混合入口和范围未知模式会停用容量换算，保留实测用量和额度趋势。
- 将 Token 数、模型、`service_tier`、所选口径计价值和 `X-Codex-Primary-*` 额度元数据持久化到独立的 SQLite 数据库。
- 自动从 models.dev 同步 OpenAI API 价格，并从官方 Codex 价目表同步订阅 Credits。
- 计算缓存读写、输出 Token，以及输入超过 272K Token 时的长上下文价格层级。
- 仪表盘提供三种计价口径：**官方 API 美元价**、**Codex Credits（新安装默认）**和**自定义美元价**。公开价目表与计算出的额度等价值并列保留。所有模型与 Token 项使用同一个输入锚换算，只有所选锚定模型的输入价固定为公开价。各项区分独立标定、模型用量构成的综合估计和未标定先验；缓存写入没有独立学习参数。自定义口径不使用学习器调整。旧计价名称仍作为兼容别名接收。保存立即返回后台任务 ID，以每批约 500 行的短事务重算历史。
- 按账号的 **近期模型用量** 表可查看最近 24 小时、7 天或 30 天各模型的请求、失败、未缓存输入、缓存读写、输出及总 Token、官方 Credits 参考值、学习器估计的分模型额度消耗和当前口径计价值。表格还按各周期“每 1% 计价值”分摊当前口径用量，并显示与账号实测额度增长的差异。实测额度增长仍属于整个账号；分模型份额明确标为估计。没有官方 Credits 单价的模型标为未收录。
- 为主额度、周额度、Spark 与 Spark 周额度建立首次跨整数读数的 `quota_segments`，保存 lag 0/1/2 特征及失败、未知模型、重置、异常、长空档标记。相差两分钟以内的重置时间合并；同一个旧周期内确认的 29%→0% 读数跳变另建学习阶段。升级时一次性回填历史，后续跨越仅刷新受影响阶段。另有幂等历史修复，将旧版误合并的长期提前重置拆成独立周期并重归属事件和样本。
- 学习器将各周期容量与模型价格分开，采用 Huber 损失、默认 21 天半衰期、对数高斯先验和近似不确定区间。是否可标定取决于同周期有效对照，不能仅看请求数或 Token 总量。输入、缓存、输出有独立对照时分别拟合；三项均无法拆分，但模型整体贡献可辨识时，可先估计模型综合倍率，不冒充三项独立价格。已有部分独立证据的模型保留这些分项系数，同时可对已观察到、尚未拆分的其余项估计联合倍率，绝不重复乘到独立项上。综合或联合估计须通过条件可辨识性及按时间顺序的验证才应用；训练和最终拟合控制的分组必须一致，验证只计入该分组的实际暴露。不含新模型的旧周期不再稀释它的构成变化指标。失败请求、重置异常和未知价格仍排除，同周期长间隔仍可利用。Fast 与长上下文区分有先验约束的暂估和独立标定：弱但有效的对照保留明确标识的暂估值与区间，完全没有对照时保留先验。两者无法拆分时只估计组合模式，且仅对同时满足两个条件的用量应用。参考值是约定，不是实测结果。每次新跨越更新容量，定期从保留的原始观测重新拟合，不把旧拟合重复算成新证据。公式升级会重建旧拟合；逐请求额度分摊仍是估计，不是上游账单。
- 新增**被动引导式标定**：选择账号、基准模型、有待标定项的目标模型和每阶段额度目标（默认 5%）。仪表盘追踪同周期的两段纯模型用量、跨越点及按当前计价口径计算的非目标模型污染（超过 5% 警告），完成后重拟合权重并对比目标输入倍率的前后区间。周期重置会使会话作废。`GET /calibration` 返回状态和请求 ID 段，`/calibration/start`、`/calibration/end`、`/calibration/cancel` 分别用于开始、结束阶段和取消；不会生成探针或模型请求。
- 价格表按输入、缓存读取、输出列出计算价、官方价、来源、相对差异和区间。只有锚定输入项按约定差异为零；标定也使用所选输入基准，切换锚时保留原始样本重新拟合；先验项与缓存写入仍使用一致的换算单位。未标定项显示先验不确定性，不伪装成零宽度的实测区间。已列模型的 API 与 Credits 基础价相差 25 倍，缓存写入、长上下文与速度层级另有规则。`capture_codex_headers` 不记录无分析价值的 `X-Codex-Turn-State`。
- 价格表展示 GPT-6.3 Astra、GPT-6.2 Astra 和 Sol、`gpt-6-chat-thinking`、其他已公开报价的 Codex 模型、所选锚和有效样本中的模型。旧模型价格仍留在本地，供历史请求计价。顶部账号选择器缩短后可悬停查看完整名称。**同步价格**立即检查两处价格来源；**刷新数据**重读插件已经记录的数据，并在按钮旁显示完成状态。两者都不会向上游请求新的额度样本。
- 估计完整周期与剩余额度的 Token/计价等效容量，并提供四分位数区间和置信度；还会把所选周期的完整计价值和剩余计价值分别换算为各模型按实际请求结构估算的总 Token 数，以及仅用于未缓存输入、输出或缓存命中的 Token 数。
- 展示实际额度轨迹、可持续基准、累计平均预测、近期速率预测、预计耗尽时间、计划重置时间和倒计时。
- 为每个已确认的额度周期建立独立账本；重置后，旧周期仍可在下拉框中选择和回看。已关闭周期按最后被采样接受的额度计划回看，不会追加下一窗口尚未确认的响应头；即使旧采样器漏采了恢复后的低读数，已确认的异常恢复仍有效。这项历史读取修正不改写或删除原始记录。
- 将 `gpt-5.3-codex-spark` 响应头视为独立额度口径和周期。当 Spark 返回“5 小时 Primary + 周 Secondary”组合时，两个 Spark 轴分别计算百分比、重置周期、容量估算和月度汇总，不再把 5 小时窗口当成周限额。Spark 的实际 Token、请求数、计价值和额度消耗当量不会创建、拆分、估算或累加到主额度；仪表盘可通过页面顶部的可选开关在主额度内容下方显示完整 Spark 统计。
- 只有当最新主额度窗口被检测为约 5 小时，并且同时存在有效的 `X-Codex-Secondary-*` 响应头时，才把 Primary 作为独立 5 小时额度、Secondary 作为独立周限额；两者分别计算使用率轨迹、重置周期、Token/计价值等效容量、月度额度当量，并在仪表盘分区展示。未检测到 5 小时主额度的账号（包括只有周限额的 Pro 账号）继续沿用原来的单窗口逻辑，不会启用或计算 Secondary 周限额区域。
- 按响应头实际观察时间排序额度证据；计划周期切换需连续两个成功观测一致。提前重置需三个成功、稳定且跨越至少 60 秒的观测；对于此前未出现的完整新窗口计划，只要读数始终不高于旧峰值的一半，也能确认超过 5% 的稀疏采样。
- 检测“上游额度状态临时切换、随后又恢复原重置计划”的已确认异常。两分钟以内的重置时间抖动不视为状态切换；真实窗口长度变化和较大重置回退仍须重复证据确认。恢复当前额度，同时将异常区间以红色曲线色带和证据卡保留，并从容量与近期速率估算中排除。升级会重建派生学习段，移除旧版因时间抖动产生的排除标记，不删除原始请求、额度样本或周期。如果此前已推断出提前重置边界，在原计划到期前，两个一致的成功观测恢复原计划及原峰值附近用量时，会在事务中撤销该边界。
- 兼容已耗尽的 5 小时主额度在使用率下降前先延后 `reset_at` 的行为：立即关闭已到期周期，将沿用的 100% 读数隔离到出现新鲜使用率为止，并在下一条新鲜使用率到达时依据保留的原始观测自动修复已被污染的进行中周期。
- 提供显式的历史伪提前重置预览/修复接口；原始用量记录保持不变，已确认的正常周期不会被合并。
- 增加自然月统计：实际 Token、所选口径请求计价值、请求数、涉及周期数、已确认重置数、提前重置数、累计额度消耗当量、重置时未消耗额度，以及本月开始周期的估计总容量。
- 自动跟随官方 CPA 或 CPAMP 面板语言，支持中英文手动切换，并在浏览器中保存选择。
- 提供响应式账号工作台：桌面端主从详情、移动端列表与详情返回、账号搜索和 `Ctrl/⌘ K` 快速定位、键盘标签导航、就地操作，以及可见的加载、空、错误和离线反馈；支持深浅主题和减少动态效果。嵌入式实现将 [shadcn/ui Sidebar](https://ui.shadcn.com/docs/components/base/sidebar)、[Tabs](https://ui.shadcn.com/docs/components/base/tabs) 与 [Command](https://ui.shadcn.com/docs/components/base/command) 的交互结构适配为原生 HTML 控件，无需外部运行时或 CDN。
- 将预测周期选择与曲线范围分离：切换预测周期会更新该周期的全部统计数值，并将曲线范围自动重置到该周期；手动曲线范围可以跨越多个周期，但只改变曲线显示，统计数值仍严格归属于所选预测周期。各周期按真实时间分别分段绘制，x 轴每一天一格，并高亮当前预测周期。
- 默认保留 365 天数据，不存储请求正文或响应正文。
- 可独立于 CPA Manager Plus（CPAMP）运行。

审核方法、回归用例和实测误差见 [v0.19.1 标定审核记录](output/release-review-0.19.1/report.md)。

## 计价口径

仪表盘可选 `api`、`credits`、`custom`。API 和 Credits 按 `adj(模型, Token类型) / adj(锚定模型, input)` 换算。输入锚只确定单位，不代表其缓存和输出也已独立标定；公开价目表保持原样并同时展示。先验项也参与同一单位换算，继续明确标为未标定。模型综合估计描述已观察到的用量构成，不能证明各 Token 单价。自定义口径可编辑输入／缓存／输出／缓存写入美元价、Fast 倍率和长上下文设置；“恢复官方价格”重置草稿。以上仅影响插件估值，不改变上游计费。

`POST /pricing-settings` 立即返回 HTTP 202 和任务 ID；通过 `GET /pricing-settings/task?id=<id>` 查看请求／样本进度。任务进行中再次保存返回 409。切换基准重拟合时，`progress.stage` 为 `fitting`，`fits_done` / `fits_total` 返回滚动拟合的完成次数；仪表盘两处状态区均单独显示重拟合进度，不再误显示成历史请求重算 0%。任务读取快照前先切换内存口径，让新请求立刻使用目标价格；历史行按批次更新，`recalculating` 标明期间可能短暂混用新旧值。失败时按批恢复旧口径和历史值。旧接口名称 `legacy_api`、`current_api` 映射到 `api`，`learned` 映射到 `credits`；已有保存设置升级时后台分批迁移，不因重计价拖慢插件注册。CPA 重复下发相同配置时幂等返回，保留当前任务和已注册接口能力。

`GET /pricing-settings` 通过 `available_modes` 列出 `api`、`credits`、`custom`。`/prices` 的 `component_adjustments` 返回各项倍率、区间、来源及标定状态，`anchor_adjustment` 返回共同输入锚，另可附带模型综合估计 `pooled`。`/weights` 记录 `reference_model` 和 `reference_input_credits`，并返回 `component_diagnostics`、`modifier_diagnostics`、`pooled_models`、可选的组合估计 `fast_long` 和被动建议 `guidance`。价格行另标明实际应用倍率的来源和不确定性，`provisional` 暂估不等于独立标定。综合估计证据包含按时间划分的训练／验证段数、先验与候选的预测误差及是否接纳，另保留已观察的 Token 构成。被拒绝的候选不会作为生效值。兼容字段 `adjustment` 仍仅描述输入项。 联合分组在 `pooled` 中以 `scope: "residual"` 和受控的 `token_types` 标识；分摊项以 `joint` 为来源，仍不算独立实测，保留官方组内比例及明确的结构不确定性。模型整体综合估计以 `scope: "model"` 标识。验证拒绝或训练分组变化的候选保持未应用，未观察到的项继续保留先验。

所选 `anchor_model` 同时作为学习器的输入基准：该模型的未缓存输入权重按约定固定为 **1**，不代表独立实测；缓存和输出仍可分别或联合标定，不改变固定的输入基准。其他模型（包括曾经的基准模型）统一接受独立分项或经验证的综合标定条件检查。新安装初始选择 GPT-6 Astra，但可选择任何目录中输入价格为正的模型；不需要 GPT-5.6 Sol 的样本或价格条目。已有保存的选择保持不变。切换锚会先执行 `fitting` 重拟合阶段，再分批重计价，不删除原始请求或额度样本。拟合持久化 `reference_model` 和 `reference_input_credits`，在线周期尺度绑定该单位，不能跨不兼容基准混用。v0.20 之前没有基准元数据的拟合仅按历史 GPT-5.6 Sol 基准识别，并按当前资格版本 9 重新生成。在线尺度基准还记录公式版本，即使锚未变，也不会将旧的互斥模型尺度混入混合公式。旧拟合过渡期间的反向锚定换算以 `inverse_anchor` 标识，不计入独立实测或模型综合标定。仪表盘分别展示所选基准、单项标定、综合证据及已有样本但未能区分权重的模型；有样本不等于能够独立标定。

历史数据较多时，滚动回测会拉长模型重拟合的间隔，每个 lag 最多拟合 12 次。回测仍会评估每个留出的跨越点、比较三个 lag，并在重计价前使用所选 lag 的全部合格证据做最终拟合。

## 估算方法

对于同一额度周期内相邻的额度增长样本：

```text
完整周期 Token 等效容量 = ΔToken × 100 / Δ额度百分比
完整周期计价值等效容量  = Δ计价值 × 100 / Δ额度百分比
```

仪表盘取所有有效增长区间估计值的中位数，并用 P25–P75（Q1–Q3）表示不确定性区间。由于额度响应头通常只提供整数百分比，早期估计可能波动较大；随着已覆盖额度百分比增加，结果通常会逐渐稳定。

额度消耗预测会比较当前周期的时间进度和已用额度：

```text
时间进度       = 已经过秒数 / 周期总秒数
累计日均速率   = 已用额度百分比 / 已经过天数
重置时预计用量 = 已用额度百分比 / 时间进度
预计耗尽时间   = 周期开始时间 + 已经过时间 × 100 / 已用额度百分比
```

绿色线表示在重置时恰好达到 100% 的可持续基准速率；紫色线表示累计平均预测；橙色线表示近期约 24 小时的速率预测，近期样本不足时回退到累计平均预测。如果官方提前补充额度但 `reset_at` 没有改变，新周期会从首次确认的低用量观测开始，并以缩短后的剩余区间进行预测。

### 采集覆盖范围

额度百分比和重置时间反映上游账号的整个额度池；Token、请求数和计价值只包含经过 CPA 采集的流量。仪表盘会分别标明这两种来源，并展示最近额度观测时间。

在 **本账号采集范围** 中选择模式并保存，设置按当前 AuthID 分别生效：

| 模式 | 界面选项 | 容量换算 |
| --- | --- | --- |
| `cpa_only` | 假设全部用量经过 CPA | 在明确标注此假设的前提下启用；未配置账号默认使用此模式，保留现有估算 |
| `mixed` | 混合入口（CPA + 直连等） | 因部分用量未被采集而停用 |
| `unknown` | 覆盖范围未知 | 在明确采集范围前停用 |

设置保存在 SQLite 中，插件和浏览器重启后仍会保留，并应用于该账号当前与历史的主额度、周额度和 Spark 视图。保存只改变估算的展示和解释，不会改写原始请求、计价值、采样或周期边界。切回 `cpa_only` 后，会从保留的数据恢复现有计算结果。

例如，CPA 记录 60 万 Token，账号额度池却消耗了 12 个百分点，即使其中只有 6 个百分点来自 CPA，公式仍会得到 500 万 Token 的估计。插件无法仅凭百分比补回直连入口的 Token。更多样本或模型价格倍率都不能确认采集是否完整，因此界面将 **采样充分程度** 与覆盖假设分开展示：前者只衡量有效增长区间和百分比跨度，不代表所有入口都已采集。

混合和未知模式会保留账号额度观测、CPA 实际用量、重置历史及基于百分比的消耗趋势；停用完整周期容量、剩余 Token/计价值、按模型换算、容量轨迹和月度容量汇总。趋势反映整个额度池已观测区间的历史节奏，会随入口比例和未来使用方式变化；直连活动也只有在后续 CPA 请求带来新响应头时才能被观察到。

### 周期识别与月度统计口径

`reset_at` 表示上游计划的未来重置时间，本身不能证明已经重置。计划周期切换需两个成功观测一致指向旧边界后的新窗口。提前重置会保留旧计划和用量基准，直到同一额度口径下至少三个成功、非递减的候选读数跨越 60 秒。计划不变时，读数仍须不超过 5%；对于重置时间更晚、此前未出现的完整新窗口，超过 5% 的读数只要始终不高于旧峰值的一半，也可参与确认，并且推导的窗口起点不得比最近旧计划观测早超过五分钟的计划容差。这覆盖 `80% → 2% → 9% → 10%` 及首次观测已超过 5% 的场景。确认保留整段连续观测，插件重启后仍可继续。新周期从首次真实候选请求开始，不会生成推导的 0% 采样。失败、乱序、回弹或不一致的观测无法确认候选。只有正式采纳的额度采样才能确立“已知计划”，恢复这类计划时，即使重置时间向后移动，也按可能的额度状态回滚处理。

新旧窗口响应头交错超过五分钟时，如果新计划从声明的窗口起点到最后一条旧响应头之间持续有不超过 5% 的成功读数，且间隔均在五分钟内，插件会继续保留旧用量基准。交错结束后的连续读数仍须满足确认条件。确认后，新周期从最早匹配的低读数请求开始，迟到的请求会补入所属周期的累计采样。

`0.25.1` 会重新检查因响应头长时间交错而漏记的重置，包括已完成 `0.21.3` 修复的数据库。修复会保留已有周期边界及已知计划回滚，在同一事务中重新归属请求与采样、剔除边界之后的旧计划过期采样、重算周期累计值并使旧拟合失效，随后重建派生额度区间。原始请求只调整周期归属。升级前应先在线备份 SQLite。修复使用已保存的观测记录。

旧额度未用完就到期时，新完整窗口可能从之后的首次请求才开始。超过五分钟、甚至空闲多日的间隔也可识别，但必须已过旧到期时间、套餐与窗口长度兼容，且声明的新窗口起点不晚于观测时间加时钟容差。仍需两个一致的成功观测确认；待确认期间保留旧重置计划及峰值。旧周期在原定到期时间关闭，新周期从声明的激活时间开始，旧到期时间之后的请求归入新账本。旧额度未达到 100% 时同样适用。

推断出的“计划延后型提前重置”可由后续证据纠正。在原计划到期前，连续两个成功观测恢复原重置计划，并回到旧峰值附近或更高的用量，且这段恢复观测未出现实际补充额度后的低读数时，会在同一事务内重新打开前一周期并合回当前周期。单条恢复观测会保留为待确认，当前计划暂时不变。原始请求和额度采样全部保留，累计采样账本重新计算，完整的 `A → B → A` 历史可继续识别为异常。若实际补充额度后恢复原计划时用量仍低，随后正常消耗到旧峰值，则不会合并。观测无法区分实际补充额度与上游修正时，自动推断仍采取保守规则。

额度证据按响应头被观察到的时间排序：流式请求使用“请求时间 + TTFT”，没有 TTFT 时使用总延迟。实际 Token 和自然月请求归属仍按原始请求发生时间计算。采样基线按上游声明的重置计划分别维护，因此服务端确认回滚后，当前百分比可以下降，不会继续卡在临时高值。当重复出现的另一套计划随后恢复为原计划时，API 会报告 `upstream_regime_reverted` 异常；仪表盘用红色保留该区间，在两侧切断估算，并从可信样本继续预测。异常前、开始、峰值和恢复四个精确锚点会从保留的原始请求中重建。整周期图只画一条细的标准尖峰，不再把密集异常采样重复叠画；异常卡中另有可读的局部迷你曲线。容量估计轨迹在异常区间内保持断开，并在恢复边界沿用最后一份可信估计立即续上，即使旧版插件没有采到恢复后的低百分比也不会留下额外空白。

Spark 使用与 Codex 主额度相互独立的模型专属额度口径和重置计划。检测到 5 小时 Spark Primary 时，它会始终保留为 Spark 5 小时轴；对应的周 Secondary 响应头进入独立的 `spark_weekly` 轴。两个轴的百分比、重置周期和容量估算不会混合，但实际 Token 和计价值都来自同一批 Spark 请求。旧的、只有单个周 Primary 窗口的 Spark 历史观测仍保持单窗口行为。Spark 请求不会进入主额度的自然月实际 Token、请求数、计价值、周期账本、曲线、额度消耗当量或容量估算。Spark 任一轴的计划重置时间如果在旧边界到达前发生修正，而使用率仍连续增长，只会更新对应的当前周期，不会制造重叠周期或重复累计请求。仪表盘默认隐藏 Spark 额度；勾选页面顶部的**显示 Spark 额度**后，会在全部主额度内容下方展示检测到的两个 Spark 轴，并为两者分别绘制额度、累计 Token 和累计计价值曲线及完整月度周期表。周限曲线始终覆盖上游声明的完整 7 天周期，并在图表上方明确显示周期起点与预计重置时间。插件不会主动轮询上游额度，仪表盘的**刷新**按钮也只会重新读取已保存的观测。如果 Spark 计划重置已经到达，但之后没有新的 Spark 请求，插件会在计划边界关闭已过期周期，并按上一周期计划推算当前窗口与下次重置时间；当前使用率会保持为**待采样**，直到下一次成功 Spark 请求返回新的响应头；新的计划窗口仍需两个一致的成功观测才能正式确认。

图片生成响应的 `X-Codex-Active-Limit` 为 `imagegen` 或以 `imagegen_` 开头时，归入独立的 `image` 口径，不会覆盖主额度重置计划，也不会进入主额度曲线、实际用量、自然月统计、标定、额度分摊或容量学习。即使关闭原始响应头采集，这一识别仍然生效。如果缺少额度池响应头，模型或别名为 `gpt-image-*` 且 Primary 窗口恰好为 24 小时时，也会隔离。历史图片请求若明确返回正常的 `premium` 额度池，或只有周窗口，仍保留主额度归属；不会仅凭模型名移动旧用量。

升级时会执行一次事务性修复：重归属有明确证据的图片额度记录，移除错误写入主曲线的采样，恢复受影响周期的重置计划，并重算主额度累计用量。派生区间和拟合结果随后重建。原始请求 ID、时间、响应头、Token 数和计价值保持不变；图片请求以 `quota_scope: "image"`、`cycle_id: 0` 保留在 SQLite 中。目前不提供独立图片额度仪表盘。升级前应先在线备份 SQLite 数据库。

自然月统计以 Asia/Shanghai 为边界：

- 实际 Token 和请求数按请求发生时间归属月份；请求计价值使用当前选择的计价口径，并按同一时间归属；
- 额度消耗当量是归属于该月的额度百分比增量之和，因此跨多个周期时可以超过 `100%` 或 `1.00×`；
- 重置次数和重置时未消耗额度只统计已确认的定时重置、提前重置及迁移得到的历史重置；
- 月度估计总容量汇总“在所选月份开始”的各周期完整容量中位数；它仍是当前请求结构下的等效估计，并非官方配额；
- 如果某个周期跨越月初，且月初之前没有可用于建立基线的样本，额度当量统计会标记为“部分覆盖”。

## 安装

### CPA 插件商店

可直接在 CPA 管理中心的**插件管理**页面安装最新版本；插件市场会跟随本仓库最新的兼容 GitHub Release。

### 手动安装

从 [GitHub Releases](https://github.com/Autsunset/cpa-quota-estimator/releases) 下载与运行平台匹配的压缩包，将其中的动态库解压到对应的 CPA 插件目录，例如：

```text
plugins/linux/amd64/cpa-quota-estimator.so
plugins/linux/arm64/cpa-quota-estimator.so
plugins/darwin/arm64/cpa-quota-estimator.dylib
plugins/windows/amd64/cpa-quota-estimator.dll
```

可在 `config.yaml` 中加入以下配置：

```yaml
plugins:
  configs:
    cpa-quota-estimator:
      enabled: true
      data_path: /CLIProxyAPI/data/cpa-quota-estimator.sqlite
      sample_interval_minutes: 5
      price_source_url: https://models.dev/catalog.json
      codex_price_source_url: https://learn.chatgpt.com/docs/pricing.md
      price_sync_interval_minutes: 1440
      pricing_mode: credits # credits (default) | api | custom
      anchor_model: gpt-6-astra
      long_context_threshold: 272000
      history_days: 365
      capture_codex_headers: false
      weight_half_life_days: 21
      weight_random_walk_sigma: 0.35
      weight_fit_interval_minutes: 60
  enabled: true
```

重启 CPA 后，日志中应出现：

```text
plugin registered plugin_id=cpa-quota-estimator plugin_name=CPA Quota Estimator
```

> **升级安全提醒：** 如果当前 AI 客户端通过 New API 和 CPA 访问上游，升级插件时不要停止 CPA 或 New API，也不要执行 `docker compose down`。应在服务保持运行时完成下载、校验、在线数据库备份和插件文件原子替换，最后只执行一次 CPA 重启并立即检查健康状态与插件注册日志。直接停止任一服务可能切断当前 AI 会话，使维护过程无法继续。

在 CPAMP 中打开**额度容量预测 / Quota Estimator**。仪表盘会优先复用已认证的插件桥接；同源部署且桥接不可用时，也会自动复用 CPAMP 通过**记住密码**选项持久保存的 Management Key。跨域部署或 CPAMP 未持久保存登录态时，才回退到 CPA Management Key 登录。此时勾选**在此浏览器记住密钥**后，兜底密钥会保存在当前浏览器的 `localStorage` 中；不勾选则仍只保存在当前标签页的 `sessionStorage` 中。共享设备请勿开启持久保存。

> **冷启动说明：** 安装插件后并不会立即看到额度。插件完全被动，只记录真实流经 CPA 的请求，也无法回补安装之前的历史用量。全部账号概览会尝试从受保护的 CPA `auth-files` 管理接口合并已配置的 Codex OAuth；尚未流经 CPA 的账号会显示为“等待首次经 CPA 调用”，而不是被误判为凭证丢失。首次真实的 Codex 请求之后，才会出现当前剩余额度和重置时间；只有当记录样本之间的已使用额度百分比确实增长（Δ已使用百分比 > 0）时，才开始计算容量估算。由于额度响应头只提供整数百分比，首个可用估算可能需要多次请求才会出现，并随着消耗累积逐渐稳定。

插件升级会原位迁移 SQLite。历史漏识别的确认重置已由幂等流程修复；伪提前重置链的修复仍须显式调用管理接口。已有保存的旧计价名称映射到三个现行口径，保留的请求和样本计价值从原始 Token 重算。Docker 部署应持久化 `data_path` 所在目录，默认是 `/CLIProxyAPI/data`。

插件启动时及之后默认每 24 小时检查 models.dev 的 [OpenAI API 价格](https://developers.openai.com/api/docs/pricing) 和独立的 [Codex Credits 价目表](https://learn.chatgpt.com/docs/pricing)。成功请求使用尚未计价的 GPT 模型时，会安排提前检查；这类检查最多每小时一次。两个来源可独立更新，暂时失败或下架条目时保留本地旧价，价格新增或变化后自动补算保留的历史用量。离线时，常用模型可使用内置价格。

GPT-6.2 Astra 的 Standard API 单价为每百万 Token 输入 $8、缓存读取 $0.40、30 分钟缓存写入 $10、输出 $40；Standard Codex 单价为输入 200、缓存读取 10、输出 1,000 Credits。GPT-6.2 Sol 对应的 API 单价为 $2 / $0.10 / $2.50 / $10，Codex 单价为 50 / 2.5 / 250 Credits。两个来源暂未查到 `gpt-6-chat-thinking` 的公开报价，插件会采集请求并标记暂无报价，也支持在自定义计价中填写已知单价。任一公开价目表都不能单独确定账号套餐内含额度。

`0.24.1` 的价格表区分 Fast 套餐扣量与付费 Credits 倍率。
插件识别推理强度为 `xhigh` 的 `gpt-6.3-astra`，也兼容 `gpt-6.3-astra(xhigh)`。
其 Standard 单价与 GPT-6.2 Astra 相同。推理强度不决定速度档位，也不额外加价。
GPT-6.3 Astra 的 Fast（`fast` 或 `priority`）默认 2 倍，暂未内置该模型的 Ultrafast 报价。

### 升级与生命周期恢复

`0.21.4` 实现了 `plugin.quiesce`：停止接收新的数据库操作，取消后台任务，等待已接收的操作与独立检查点完成，将待写入的丢失用量统计落盘，然后关闭 SQLite。重复停止会保留清理错误。统计落盘失败后，`plugin.reconfigure` 必须重新打开原 `data_path` 并保存待写入统计，才能恢复运行；恢复成功前拒绝切换到其他数据库。

`0.22.3` 把插件的 C 侧按可移植的 x86-64 基線编译（`-march=x86-64 -mtune=generic`）。构建机的 GCC 默认在 `runtime/cgo` 的 `x_cgo_sigaction` 里生成了一条 BMI2 的 `shlx`；目标宿主 CPU 没有 BMI2，因此即便 Go 代码本身是基線，库也会在 CPA 的 dlopen 预检阶段 `SIGILL`。现在 C 编译参数显式固定，并以宿主自身的 dlopen 预检作为验收门槛。已对 CPA v8.0.74（宿主 Go 1.26.10）验证。

`0.22.2` 把构建工具链固定到 Go 1.26.11 —— 这是针对 CPA v8.0.74 宿主（用 Go 1.26.10 构建）实测可用的版本。此前用 Go 1.27.4 构建的产物在目标宿主上加载失败，实测可通过的是 Go 1.26.11 与 Go 1.24.13。相对 `0.22.1` 没有生产代码改动。

`0.22.1` 把 CI 与发布工具链固定到受支持的补丁版本，并把模块最低 Go 版本提高到 1.24.1：Go 1.24.0 的 arm64 编译器会损坏堆（`golang/go#71938`），导致 arm64 发布构建失败。相对 `0.22.0` 没有生产代码改动。

`0.22.0` 将 SQLite 驱动升级到 `modernc.org/sqlite` v1.41.0：上游现在会在查询被取消时关闭自己已创建的 Rows（`stmt.go` 的取消分支）；旧版本把 Rows 交给调用方后又丢弃，导致已准备的 statement 泄漏。泄漏的 statement 会让 `sqlite3_close_v2` 无法完成，于是连接池报告 0 个连接、操作系统却仍持有数据库文件句柄（可确定性复现为“池 0、残留 4 个 fd”），驱动同时还会滞留内存。本版本同时包含 `0.21.5` 的 checkpoint worker 与归因分页、`0.21.6`/`0.21.7` 的连接排空与关闭失败上报。**从源码构建插件现在需要 Go 1.24.1 或更新版本**（Go 1.24.0 存在 arm64 编译器缺陷 golang/go#71938，已在 1.24.1 修复）；CI 与发布流程固定使用经对 CPA 宿主验证过的 Go 1.26.11，并显式传入可移植的 amd64 C 基線。预编译的 C ABI 插件不受影响，CPA 宿主无需更换 Go 版本。

`0.21.7` 让关闭在临时连接未能排空时**失败**：排空错误与主库关闭错误合并返回，并保留 cleanup 错误，`plugin.reconfigure` 必须先重新打开同一 `data_path` 才能恢复，因此 quiesce 不会再在驱动可能仍持有数据库文件时报告干净退出。checkpoint 使用的临时连接同样记录，管理接口概览提供 `db_drain_failures` / `last_db_drain_error` 便于观测。请部署此版本：它包含 `0.21.6` 的连接排空与 `0.21.5` 的 checkpoint、归因回写改动。

`0.21.6` 在报告关闭完成之前真正排空已取消的 SQLite 连接。`database/sql` 对已取消事务的回滚是异步的，因此 `Close` 可能在驱动仍持有数据库文件句柄时就返回；Windows 的测试清理把它暴露为 `TempDir: file in use`，Linux 回归诊断在 100 次中复现了 97 次、每次残留 4 个句柄。现在主库与临时只读连接都会在有限时间内等待连接池归零，管理接口概览会报告 `db_drain_failures` 与 `last_db_drain_error`，不会把排空超时当成干净退出。同一回归在修复后 100/100 通过。请部署此版本而不是 `0.21.5`。

`0.21.5` 把 SQLite 的 WAL checkpoint 放到独立的后台 worker 上，不再与维护 goroutine 共用调度，因此耗时数分钟的权重拟合或分段重建不会再让 30 秒的 checkpoint 节奏完全停摆；归因回写改为固定上界的 keyset 分页写入，不再先把全部事件物化成切片。在 275,396 条事件的生产库上，归因回写的堆峰值从 23.9 MiB 降到 3.7 MiB，输出完全一致（派生归因全表校验和、行数、Token 总量均相同）。不涉及表结构、额度公式或依赖变化。本次只针对归因回写峰值与 checkpoint 调度，不代表已修复宿主侧全部内存问题。

升级时请继续采用受控重启 CPA 进程的方式。安装此版本无法让已加载的旧插件获得 quiesce 能力。无损热更新还需要宿主在替换期间暂存并补发用量事件，并在 quiesce 失败时中止替换；仅更新插件尚不能提供这些宿主侧保障。升级前请在线备份 SQLite。

## Token 与计价值计算规则

Token 图表使用输入 Token 与输出 Token 之和。缓存 Token 通常已经包含在输入 Token 中，因此不会重复相加；计价值计算仍会单独应用缓存费率：

```text
缓存读取     = max(CacheReadTokens, CachedTokens)
非缓存输入   = max(InputTokens - 缓存读取 - 缓存写入, 0)

计价值 = 非缓存输入 × 输入费率
       + 缓存读取 × 缓存读取费率
       + 缓存写入 × 缓存写入费率
       + 输出 × 输出费率
```

当前价格按每百万 Token 计算，`api`／`custom` 单位为美元，`credits` 单位为 Codex Credits。`ReasoningTokens` 已包含在输出 Token 中，不重复计量。有支持的独立项可调整自己的相对单价，综合估计与先验分别标识；所有计算价共用同一个输入锚换算。

**Fast** 在[官方价目表](https://learn.chatgpt.com/docs/pricing)中有两种口径。
GPT-6 Astra 和 GPT-6.1 Sol 为**套餐 2.5 倍、付费 Credits 2 倍**；
GPT-6.2 Astra、GPT-6.2 Sol 和 GPT-6.3 Astra **两者均为 2 倍**。
额度学习器按模型使用同步的套餐倍率。`/prices` 中，`included_fast_multiplier` 是套餐倍率，
`official_fast_multiplier` 是付费 Credits 或 API 参考倍率，`fast_multiplier` 是实际应用的估值倍率。
不确定性只描述估值，不适用于官方倍率。

没有独立标定或暂估结果时，估值采用付费倍率。
组合估计仅用于 Fast＋长上下文同时成立的用量，不证明两个单项的倍率。
默认每小时更新模型参数，按时间顺序的回测最多每天一次，也可手动标定触发。
被动建议提示有帮助的同周期模型对照或 Token 构成变化，不会自动发送付费探针。

**Ultrafast** 是独立的 `service_tier`。GPT-6.2 Astra 和 Sol 的套餐用量初始倍率为 **6 倍**；[付费 API](https://developers.openai.com/api/docs/guides/ultrafast-mode) 和 [Credits](https://learn.chatgpt.com/docs/pricing) 在太平洋时间 2027 年 2 月 28 日结束前默认为 **3 倍**，之后为 **6 倍**。GPT-6 Astra 和 GPT-6.1 Sol 不参与此优惠，**付费 6 倍、套餐 8 倍**。重计价以请求时间为准，不按重算当天的倍率回填。其他模型分别使用各自的公开倍率，缺少报价时不会按 Standard 或 Fast 计价。

学习器按模型比较同周期的 Ultrafast 用量，和 Fast、长上下文分别标定。`/weights` 返回逐模型的 `ultrafast` 估计。没有有效对照时保留套餐先验，证据较弱时标为暂估。`/prices` 区分付费、套餐及实际应用的倍率。标定只影响额度等价估值，不改变官方 Credits 列。升级时会重建速度特征并重算历史价格，不删除原始请求。

- `api`：当前[官方 API 美元价](https://developers.openai.com/api/docs/pricing)，目录滞后时使用已核实的覆盖值。所选锚定输入保持官方价，其余全部计算项使用同一个换算倍率，显示各自来源与不确定性。
- `credits`：[公开 Codex Credits 单价](https://learn.chatgpt.com/docs/pricing)，采用相同锚定规则。官方表未单列缓存写入或长上下文价格；未收录模型使用 API 价格推算。
- `custom`：逐模型编辑输入／缓存读取／输出／缓存写入美元价和 `ultrafast_multiplier`，另设全局 Fast 倍率、长上下文开关和阈值（默认 272,000 Token）。Ultrafast 留空时采用公开 API 倍率，也可填写 0.1–100。自定义计价不应用学习器价格调整。

后台重算期间仪表盘禁用设置并轮询进度。可辨识度计算按周期一次性分组观测，跳过零信息分项投影与零梯度正规方程行，不改变标定门槛或滚动验证规则。CPU 拟合及嵌套的综合估计拟合遵守任务取消和现有超时。独立只读连接先计算快照，再以约 500 行一个短事务更新请求和逐周期样本前缀和，批次之间释放写连接。任务期间新请求按目标口径计价，结束时补算新增事件影响的周期样本；接口和仪表盘以 `recalculating` 提示历史图可能暂时混用新旧值。失败会按批恢复旧设置和值。用量写入遇到 busy／超时会重试约 30 秒；最终失败记入 `metadata.dropped_usage_events` 并在仪表盘提示。拟合触发重计价须有实际使用因子变化超过 2%，且六小时最多一次；custom 不触发。WAL 检查点由独立连接执行。为兼容旧客户端，JSON 中 `_cost_usd` 字段名保留；实际单位看 `pricing_mode` 和 `value_unit`。

仪表盘按模型并列展示所选主额度周期和独立周限额（如有）的剩余与完整周期（100%）Token 估算。周期平均缓存命中率为该周期记录的缓存命中 Token 总数除以输入 Token 总数，跨月时也按整个周期统计。主额度表也展示该账号全部主额度历史记录的加权平均缓存命中率（`account_usage_mix`）。总量估算沿用该周期的输入输出占比和缓存读写占比，套用各模型的 Standard 基础上下文单价。总 Token 为输入与输出之和，缓存命中已计入输入。用量或单价不足时显示「—」。单项列分别假设全部额度仅用于未缓存输入、输出或缓存命中。

## Management API

所有管理接口均受 CPA Management Key 保护：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/v0/management/cpa-quota-estimator/overview` | 所有已记录账号的当前主额度及已检测周额度概览 |
| GET | `/v0/management/cpa-quota-estimator/usage?account=<AuthID>&days=7` | 最近 1、7 或 30 天的分模型用量、官方 Credits 参考值及账号总体额度增长 |
| GET | `/v0/management/cpa-quota-estimator/weights` | 最新学习权重、区间、倍率及诊断 |
| GET | `/v0/management/cpa-quota-estimator/weights/backtest` | 最新滚动回测四口径对照与 lag 诊断 |
| GET | `/v0/management/cpa-quota-estimator/calibration/options` | 可选模型和当前锁定先验的目标模型 |
| GET | `/v0/management/cpa-quota-estimator/calibration?account=<AuthID>` | 引导式标定状态、进度、污染及请求 ID 段 |
| POST | `/v0/management/cpa-quota-estimator/calibration/start` | 为账号和模型对开始同周期被动标定 |
| POST | `/v0/management/cpa-quota-estimator/calibration/end` | 结束当前阶段；两阶段完成后触发学习器重拟合 |
| POST | `/v0/management/cpa-quota-estimator/calibration/cancel` | 取消正在进行的标定会话 |
| GET | `/v0/management/cpa-quota-estimator/summary` | 所选额度周期与预测摘要 |
| GET | `/v0/management/cpa-quota-estimator/series` | 所选额度周期图表采样数据 |
| GET | `/v0/management/cpa-quota-estimator/monthly` | 自然月用量、重置与容量汇总 |
| GET | `/v0/management/cpa-quota-estimator/repair/early-resets` | 只读预览历史伪提前重置候选 |
| POST | `/v0/management/cpa-quota-estimator/repair/early-resets` | 在单个事务中合并当前全部候选 |
| GET | `/v0/management/cpa-quota-estimator/prices` | 各模型官方价、计算价及倍率区间 |
| POST | `/v0/management/cpa-quota-estimator/prices/sync` | 立即检查 API 和 Codex Credits 价格来源 |
| GET | `/v0/management/cpa-quota-estimator/pricing-settings` | 读取已保存的口径、锚定模型和自定义价格 |
| POST | `/v0/management/cpa-quota-estimator/pricing-settings` | 启动分批后台重算任务，立即返回 HTTP 202 和任务 ID |
| GET | `/v0/management/cpa-quota-estimator/pricing-settings/task?id=<id>` | 轮询重算进度和完成状态 |
| GET | `/v0/management/cpa-quota-estimator/coverage-settings?account=<AuthID>` | 读取账号采集模式和容量估算假设 |
| POST | `/v0/management/cpa-quota-estimator/coverage-settings?account=<AuthID>` | 保存 `{"mode":"cpa_only"}`、`{"mode":"mixed"}` 或 `{"mode":"unknown"}`，不改写用量 |
| GET | `/v0/resource/plugins/cpa-quota-estimator/dashboard` | 嵌入式仪表盘资源 |

`overview` 为每个已采样账号返回一条轻量的当前周期记录，包括计划类型、当前剩余额度、请求数、Token、计价值、完整周期 Token/计价值容量估计、置信度和消耗预测。主额度字段保留在账号记录顶层；检测到 5 小时 Primary 与周 Secondary 组合时，同一记录还会返回 `five_hour_quota_detected: true` 和独立的 `weekly_quota` 快照。响应顶层的 `pricing_mode` 与 `value_unit` 用于说明兼容字段 `_cost_usd` 当前实际表示 USD 还是 Credits。

仪表盘还会只读查询 CPA 的 Codex OAuth 清单，把未采样账号合并进同一张表格。账号只按精确的 `id`/`name` 别名匹配，不读取或暴露凭证秘密；已停用、当前不可用与仍在等待首次样本的凭证会分别展示。对于双额度账号，剩余、重置、容量、置信度和预测单元格会同时列出 5 小时与周额度，排序则使用约束更紧或状态更紧急的额度。概览支持折叠；每一列都有独立的浏览器端筛选框，点击列名可按字段类型切换升序/降序。拖动表头列边界可在 `40px` 技术下限至 `2000px` 之间调整列宽，双击拖动手柄可恢复该列默认宽度；键盘用户可聚焦分隔条后使用方向键调整（按住 `Shift` 增大步长），或按 `Home` 重置。数字和时间筛选支持 `>`、`>=`、`<`、`<=`、`=` 比较符，显示偏好和列宽会保存在当前浏览器。点击有样本的账号行即可进入现有详情视图，整个过程不会发起 AI 请求。若父面板未提供受限桥接且浏览器没有可复用的 Management Key，仪表盘仍会正常展示已采样账号，并明确提示 OAuth 清单暂不可读。

使用 `?account=<AuthID>` 可选择指定凭证；在 `summary` 或 `series` 中使用 `?cycle_id=<ID>` 可选择预测周期；在 `monthly` 中使用 `?month=YYYY-MM` 可选择月份。`series` 还可传入 Unix 秒级的 `?start_at=<时间戳>&end_at=<时间戳>`，返回左闭右开范围 `[start_at, end_at)` 内所有重叠额度周期的曲线采样点和容量估计轨迹。恰好在 `end_at` 开始的下一周期不会混入前一周期图表。

`summary`、`series`、月度汇总和概览账号记录会返回 `collection_coverage`，包含 `mode`、`configured`、`usage_source: "cpa"`、`quota_source: "account_quota_pool"` 及 `capacity_estimation_enabled`。默认返回 `configured: false` 和 `assumption: "all_usage_through_cpa"`，表示假设而非已验证的覆盖范围。估算还会返回 `coverage_mode`、`assumption` 和 `sample_confidence`。混合/未知模式下，`available` 为 false，`confidence` 为 `"unavailable"`，`unavailable_reason` 分别为 `"partial_usage_collection"` 或 `"usage_coverage_unknown"`。容量数值及区间使用 JSON `null`，容量轨迹数组为空，按模型换算清空；`sample_confidence` 和样本数仍独立保留。月度容量字段采用同样规则；`quota_coverage_complete` 仍只表示月初时间基线是否完整，不代表采集到了其他入口的用量。

`summary` 和 `series` 会返回 `remaining_by_model`；自动检测到的 `weekly_quota` 也包含自己的模型列表。每行的 `full_input_tokens`、`full_output_tokens` 和 `full_cache_read_tokens` 分别表示完整周期的未缓存输入、输出和缓存命中 Token 估算。周期用量结构 `usage_mix` 和单价足以估算时，`mixed_tokens` 和 `full_mixed_tokens` 分别给出按实际占比估算的剩余和完整周期总 Token 数。计价设置会返回 `pricing_mode` 与 `value_unit`；通过 `POST /pricing-settings` 切换口径时接口立即返回任务 ID；完成状态须查询 `/pricing-settings/task`。

当某账号的最新有效 Primary 观测为 5 小时窗口，并且同时包含更大的 Secondary 窗口时，`summary`、`series` 和 `monthly` 会返回 `five_hour_quota_detected: true`；`series` 会自动增加独立的 `weekly_quota`，`monthly` 会增加 `weekly_summary`，无需额外查询参数。周限额计算只使用带有已检测 5 小时 Primary 窗口的请求，因此只有周限额的 Pro 账号仍保持原来的主额度单窗口响应结构和统计口径。

`summary` 和 `series` 会通过 `quota_anomalies` 返回已确认的主额度临时状态切换；每项包含 `before_at`、`started_at`、`peak_at`、`ended_at`，对应的 `before_used_percent`、`anomalous_used_percent`、`peak_used_percent`、`restored_used_percent`，全部重置计划及观测数量。`series` 还会按所选曲线范围返回 `range_quota_anomalies`。异常点带有 `anomalous: true`，异常后的首个可信额度与容量轨迹分段带有 `break_before: true`；API 使用方不应跨越这些边界推算容量。

在 `series` 中传入 `include_spark=1` 会以 `spark_quota` 返回最新的独立 Spark Primary 周期。当前 Spark 响应为“5 小时 Primary + 周 Secondary”组合时，还会返回 `spark_five_hour_quota_detected: true` 和独立的 `spark_weekly_quota`。在 `monthly` 中传入同一参数会返回 `spark_summary`，双轴形态下还会返回 `spark_weekly_summary`。两份汇总都只使用 Spark 请求，且不会与主额度混合。仪表盘只会在用户启用 Spark 显示开关时传入该参数。

历史修复必须传入 `?account=<AuthID>`。应先调用 GET 并核对返回的周期 ID。候选必须属于至少两个相邻可疑 `early_reset` 边界组成的链，并且边界两侧的主额度重置计划一致。每个边界还必须满足以下证据之一：由独立口径的 Spark 低位读数触发，随后 10 分钟内主额度继续保持在前一峰值附近；或主额度低位读数不满足新确认规则并迅速回弹。孤立的提前重置会被刻意保留。POST 会重新校验每个边界，并在单个事务内应用全部候选；任何一步失败都会整体回滚。修复会保留原始 `usage_events` 以及总体 Token、费用和请求数；Spark 记录只会脱离主周期账本，同时移除其错误生成的主额度采样点和伪周期边界。调用 POST 前请先在线备份 SQLite 数据库。

## 构建

需要 Go 1.24.1+、GCC 和 CGO：

```bash
make test
make build
make package VERSION=0.25.1
```

`make package` 会在 `dist/` 下生成兼容插件商店的压缩包和 `checksums.txt`。带版本标签的发布会通过 GitHub Actions 构建 Linux amd64/arm64、macOS amd64/arm64 和 Windows amd64 版本。

可选的浏览器集成测试需要 Node.js 22+ 和 Chrome 或 Chromium，覆盖中英文、手机布局、混合/未知模式、账号隔离、设置持久化、保存或刷新失败，以及切换账号时的旧响应保护：

```bash
CPA_BROWSER_TESTS=1 go test -run TestCoverageBrowser -v ./...
```

可通过 `CPA_BROWSER_ARTIFACT_DIR` 指定截图保留目录。

## 隐私

SQLite 数据库包含凭证标识符、模型名称、Token 数、所选口径计价值、失败状态和额度元数据。它**不会**存储提示词、请求正文或响应正文。默认数据保留时间为 365 天。

## 可选的 CPAMP 授权桥接

本插件不依赖 CPAMP。自定义 CPAMP 部署可以通过受限的 `postMessage` 桥接复用现有登录状态，详见 [`docs/CPAMP_AUTH_BRIDGE.md`](docs/CPAMP_AUTH_BRIDGE.md)。无法使用桥接时，仪表盘会自动回退。

## 致谢

感谢 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) 提供底层代理能力与原生插件机制。

感谢 [Xiangzhe（@xz-dev）](https://github.com/xz-dev) 在 [PR #4](https://github.com/Autsunset/cpa-quota-estimator/pull/4) 中实现 SQLite 生命周期排空与回归测试。合并历史保留了原始贡献；维护者后续补充了清理错误保留和待写入统计恢复的修复。

感谢 [Linux.do 社区](https://linux.do/) 在测试、反馈与技术交流方面提供的支持。
