# Go CLI 配置与文件格式

按[快速开始](../README_zh.md)中的步骤构建 `fount-workloads`。运行时无需源码和额外配置目录。示例使用的路径相对当前工作目录，显式文件路径优先于 `-dir`。

## 命令与文件

| 命令 | 输入 | 输出 |
|---|---|---|
| `init` | 内置的 [defaults.yaml](../internal/config/defaults.yaml) | `-config`，默认 `output/config.yaml` |
| `generate` | `-config` | `-workload`，默认 `output/workload.json` |
| `events` | `-workload` | `-events`，默认 `output/input-events.jsonl` |
| `all` | 已有配置或内置默认值 | 在缺省路径初始化缺失的配置，再生成负载和事件 |
| `deploy` | 已校验的 `-workload` | `-deploy-dir`，默认 `output/deployment` |
| `validate` | 单份负载或批量目录，可用 `-against` 指定对照负载 | 校验结果，失败返回非零 |
| `analyze` | 单份负载或批量目录 | 单份 JSON 或逐次 CSV，默认写标准输出，`-out` 指定新文件 |
| `batch` | `-config` 指定批量 YAML，默认 `batch.yaml` | `-dir` 下的清单、汇总和各次负载 |
| `version` | 构建信息 | 版本、平台和格式标识 |

`-dir` 修改默认目录。显式指定 `-config` 时，除 `init` 外都要求该文件存在。默认拒绝覆盖。`init`、`generate`、`events`、`all` 支持 `-force`，只替换当前命令的输出。`all -force` 不重置配置。各输出先写入同目录临时文件再发布，多个文件之间没有事务保证。事件导出失败时，可从已完成的负载再次执行 `events`。成功返回 0，错误写入标准错误并返回非零状态。

## 配置覆盖与扩容

配置只接受一个 YAML 文档，必须声明 `version: 1`。省略字段沿用编译时默认值，显式零值保留，未知字段报错。例如把下面这份配置保存为 `large.yaml`，可以扩大市场同时固定每秒根请求总量。

```yaml
version: 1
seed: 43
agents: 10000
duration_seconds: 120
demand:
  rate_mode: global
  requests_per_second: 200
  arrival: poisson
quality:
  dynamic_ratio: 0
```

```sh
./build/fount-workloads all -config large.yaml -dir output/large
```

这一场景的期望请求数为 24,000，实际笔数取决于抽样。完整参数保存在 `workload.config`。请保存输入配置、生成器版本和负载文件，以便日后重放。同一二进制、相同生效配置和种子重复生成时，负载和事件应逐字节一致。

## YAML 参数

所有比例都在闭区间 [0,1] 内。下表按 [默认 YAML](../internal/config/defaults.yaml) 的层次说明各项含义。

| 配置位置 | 含义与约束 |
|---|---|
| 顶层 | `seed` 为无符号 64 位整数。`agents` 为目标人数，范围 2 至 1,000,000。`duration_seconds` 是正整数秒，转换后须能用有符号 64 位纳秒表示。 |
| `scale` | `base_agents` 为基准人数，`capabilities`、`groups`、`communities` 为基准数量。由 `mode` 选择增长方式，分别使用 `capability_exponent`、`group_exponent`、`community_exponent` 乘幂缩放，取最近整数。指数为 0 时固定该数量。结果须为正，组数不超过能力数，社群数不超过人数。 |
| `workflow` | 各组自动分层，`max_depth`、`max_inputs` 限制深度和直接输入数。先固定每个输入的结果类别和深度，再分配给具体能力。`global_dependency_probability` 控制完成首次覆盖后，剩余可共享输入从全市场匹配的概率。`entry_ratio` 为入口占比目标，复合顶层必选，其余从中间复合能力抽取。 |
| `topology` | 均衡分群。DC-SBM 的边数预算为人数乘 `mean_degree` 的一半。`degree_skew` 为连接倾向均匀区间相对 1 的半宽，`mixing_ratio` 为跨群预算比例。去掉自环、合并重边后报告实际边数，默认不保证连通。 |
| `affinity` | `groups_per_community`、`capabilities_per_community`、`related_capabilities_per_community` 分别限制每个社群的关联组数、常用能力数和相关能力数，默认 5、24、16。`primary_groups_per_community` 默认 2，表示从已选关联组中指定多少个主营组，取 0 时在各组间轮流选取能力。可选集合不足时取实际可选数。 |
| `supply` | `provider_ratio` 决定提供者人数，`per_provider` 为每名提供者的能力数，`minimum_providers` 至少为 1。总配额不足时报错。`specialization` 控制选中常用或相关来源时优先从个人主业组内选择的概率。 |
| `supply`、`demand` | 各自的 `local_ratio` 与 `related_ratio` 默认为 0.8 和 0.1，之和不能超过 1。供给端将剩余份额用于全市场抽样，相关集合为空时也将其份额转给全市场。需求端将剩余份额用于探索。 |
| `demand.professional_ratio` | 全市场由本地复合能力发起的根请求目标比例，默认 0.7。取 0 时全部由 Any 发起。取 1 时尽量用专业业务发起。 |
| `demand.personal_scope` | 依次给出 Any 可请求的核心、相关、探索能力数上限，默认 `[8, 4, 2]`。三个值为非负整数，权重大于零的来源必须有正容量。`[]` 关闭个人范围限制。 |
| `quality` | `baseline` 为对数几率中心，`dispersion` 为专业水平系数。`weights` 和 `scope_weights` 分别控制方差贡献和变化范围，每组三项按整体、领域、专项排列，和为 1。变化时只选有正贡献的层次。 |
| `quality` 动态项 | `dynamic_ratio` 是入选比例，`changes_per_second` 是每位入选提供者的泊松速率。`persistence` 为更新保留系数。`change_type` 支持 `step`、`ramp`、`temporary`，后两者用 `change_seconds` 指定正整数持续秒数。相同分量的重叠变化会跳过。 |
| `demand` 到达 | `requester_ratio` 确定活跃人数。`arrival` 支持随机错相的固定间隔 `fixed` 或泊松到达 `poisson`。`requests_per_second` 在 `per_agent` 模式下为活跃者的平均速率，`global` 模式下由活跃者按权重分配。 |
| `demand` 偏好 | 常规需求先按组、再按组内能力抽样。两层 Dirichlet 分布的集中度分别为 `concentration` 和 `within_concentration`。`persistence` 控制延续上一次活跃组的概率。偶发抽样不改写活跃组。 |

### 设置发起方式和小规模市场

只修改 `agents` 就能按综合扩张生成 16、32 或 64 节点的市场。省略 `topology.mean_degree` 时，预算为 `min(16, agents / 2)`。省略 `mixing_ratio` 时，单社群取 0，多社群取 0.2。指定了不可行的预算时仍报错。其他扩张方式需要核对能力数、社群数和供给配额，尤其是业务多样化模式在小规模下可能产生过少的能力或社群。

如果要观察小市场里的专业分工，可运行[小规模批量计划](../examples/small-markets.yaml)。它固定 24 项能力和 2 个社群，四分之一的节点只发请求。三档规模、三种发起比例和三个种子共 27 份负载，包含逐节点部署目录。

```sh
./build/fount-workloads batch -config examples/small-markets.yaml -dir output/small -jobs 2
./build/fount-workloads validate -dir output/small
```

先生成每个人的请求时刻。在所有持有复合能力的发起者的时刻中，等概率无放回抽取专业请求。笔数为全市场请求数乘目标比例后四舍五入，最多取全部合格时刻。其余时刻由 Any 发起。比例只控制根请求，执行期间的子调用不计入。若给定比例过高，CLI 报告合格时刻数和实际笔数，保留原日程。

### 选择扩张方式和初始覆盖

`scale.mode` 为能力数、业务组数和社群数提供三项默认指数。按上表的顺序，`combined` 为 0.5、0.25、0.5，`fixed` 为 0、0、0.5，`diversified` 为 1、0.5、1。显式指数逐项优先，旧配置若已写全三个指数，切换模式前应删去不再需要的覆盖项。基准规模和最终生效的指数都保存在负载中。单社群不能显式指定正的跨群比例。

默认先从主营组轮取代表性能力，再优先将其直接输入纳入常用集合。相关集合优先容纳其余直接配套能力。`workload.communities[]` 的 `groups`、`primary_groups`、`representatives`、`common`、`related` 保存实际编号。相关上限为 0 时禁用相关集合。默认关闭候选校准，按实际初始联系和供给统计覆盖。

[校准示例](../examples/coverage.yaml)指定四档候选数的期望请求比例。执行以下命令可以生成完整负载并查看统计。

```sh
./build/fount-workloads all -config examples/coverage.yaml -dir output/coverage
jq '.workload.statistics.report | {candidate_bins, by_target, by_source, calibration}' output/coverage/workload.json
```

- `coverage.target` 为空数组时关闭校准。启用时依次填写 0、1、2 至 4、至少 5 名初始外部候选的比例，四项非负且和为 1。这里统计直接联系人中的外部提供者。目标只针对 Any 请求。若没有 Any 请求，启用校准会报错。
- `coverage.tolerance` 默认 0.01，代表每档实际比例可与目标相差 1 个百分点。无法拟合期望时生成失败。期望达到目标、实际抽样超差时仍输出日程，命令行显示 `within tolerance false`。
- `candidate_bins` 给出实际笔数。`by_target` 按实际目标分为常用、相关和其余。`by_source` 用 `professional` 单列专业根请求，把 Any 偶发请求（默认为个人探索）单列为 `market`，常规请求根据其实际目标分为 `regular_local`、`regular_related`、`regular_other`。
- `calibration` 在关闭时为 `null`。启用时，`before`、`expected`、`actual`、`multipliers` 分别给出自然期望、调整后期望、实际占比和四档倍率。`within_tolerance` 要求四档同时达标。校准保持发起者、请求时间、常规偏好中个人集合与社群类别的各项交叉权重，以及偶发概率。只在已有范围内调整目标概率，个人范围较小时某些目标比例可能无法达到。比较拓扑时应复用同一份根请求，避免按新图重新校准。

### 指定业务、拓扑和供给

[八节点示例](../examples/market.yaml)可直接运行。智能体、业务组、社群和能力各自从 0 编号。按编号填写的数组长度应与缩放后的对应数量一致。

- 自动构图统一使用 `result` 类别。`branch_weights` 的第 1 至第 `max_inputs` 项分别控制相应分支数的权重。只在满足分层覆盖且不重复依赖的范围内归一化。可行范围内权重全为零时报错。
- 手工构图时，`workflow.templates` 每行定义一项能力，数组下标就是能力编号。填写 `group`、成果类别 `output`、是否为独立复合入口 `entry`、是否禁止作为其他能力的输入 `top`，以及直接输入 `inputs`。每个输入要求 `output` 和 `depth`，可用 `source_group` 固定来源，否则先从本组覆盖。叶子深度为 0，复合能力比最深输入高一层。每组至少有一项能力，每个非顶层成果须有兼容的输入位置。顶层复合能力必须标记入口，叶子不能标记入口。模板取代自动分层和入口配比，与 `branch_weights` 互斥。
- 可用 `topology.edges: [[0, 1], [1, 2]]` 直接指定全部无向联系，替代随机边预算。空数组表示没有边。自环、越界、重复边和反向重复边均报错。无论采用哪种方式，智能体编号对社群数取余得到社群编号。
- `affinity.require_related: true` 要求每个社群都有常用集合之外的相关能力。默认允许空集合并记录回退。随机拓扑的群内、跨群期望边数不得超过各自可用的无向点对数。
- `supply.per_provider_range: [3, 10]` 在闭区间均匀抽取每人的供给数。也可用 `agent_counts` 逐人指定，0 表示只参与其他活动。后者替代提供者比例和固定供给数，与范围互斥。
- `supply.provider_counts` 指定每项能力的精确提供者数，总和须等于个人供给数之和。另一种方式是用 `supply.popularity` 分配保留最低供给后的剩余名额。无法同时满足个人容量、不重复和能力配额时，生成失败。

### 指定需求和质量变化

- `demand.activity_range` 给出正的相对活跃度区间。`activity_weights` 可逐人指定，0 表示不发起请求，替代活跃比例，与区间互斥。归一化后保持全市场总速率或人均速率。错相的固定间隔在非整数周期窗口内也会产生笔数差异。
- 个人范围在整个窗口内固定。核心从社群常用集合按组抽取，相关优先从社群相关集合抽取，不足时从剩余常用能力补足。探索从市场中热度为正的剩余目标抽取。各类互不重复，均排除只有本人提供的能力。探索集合为空时，若启用了常规需求，偶发概率降为零。
- `demand.popularity` 给出各能力的相对热度。它决定探索集合内的抽样权重，并按 `public_ratio` 混入个人常规范围内的偏好。随机漂移只更新常规权重。手工指定的合格目标可以超出自动范围，超出部分记为 `explicit`。
- `demand.profiles` 按 `agent` 和能力权重 `weights` 指定初始常规偏好。`drift_per_second` 是偏好变化的泊松速率，`dynamic_ratio` 指定参与者比例。变化时以 `drift_strength` 为新分布的混合权重，余下部分保留旧偏好。非空 `demand.schedule` 取代整个市场的随机漂移，每行另给正整数 `at_seconds`，可用 `strength` 覆盖混合权重。新偏好生效后重抽活跃组。
- `quality.capability_baselines` 按能力替代统一基线。随机变化可用 `shifts` 等概率抽取带符号的分量增量，省略时使用保留系数更新。`type_weights` 按阶跃、渐变、临时变化的顺序给出三个概率。`duration_range_seconds` 指定渐变和临时变化的整数秒范围。
- 非空 `quality.schedule` 取代全市场随机变化。每行给出 `agent`、`at_seconds`、`scope`、`target`、`type`、`shift`，渐变和临时变化另给 `duration_seconds`。作用范围为整体时，目标填本人编号。其他范围须匹配已提供的业务组或能力。实际对数几率增量为 `shift × dispersion × sqrt(对应层权重)`。手工计划中同一分量的变化不能重叠。

默认采用自然覆盖、二值结果和均衡社群。负载在内存中构造和排序，峰值内存随供给数、边数、事件数及偏好版本数增长。

## CI 数量、质量与生命周期

```yaml
ci:
  count_weights: [0.80, 0.15, 0.05]
  publisher_ratio: 0.30
  publications_per_second: 0.01
  overlap_seconds: 10
  residual_share: 0.60
  persistence: 0.50
```

`count_weights` 依次为每个供给配对初始拥有 1、2、3 个 CI 的概率，三项非负且总和为 1。每名入选提供者按独立泊松过程发布新版本，`publisher_ratio` 指提供者入选比例，`publications_per_second` 为每位入选者的非负速率。`overlap_seconds` 是新旧 CI 共存的非负整数秒数。自动更新跳过同一配对尚未完成的替换。窗口结束后才到期的退出事件不写入文件。

`residual_share` 将 `quality.weights` 中第三项拆成共享专项方差和实例方差。默认 0.5 中的 0.2 由同一配对共享，0.3 属于实例。`ci.persistence` 控制相邻版本基准残差的相关性，`quality.persistence` 控制同一分量的时间变化。两者及残差占比均在 [0,1] 内。自动质量变化沿用三个共享层次。手工 `quality.schedule` 可用 `scope: ci`，此时 `target` 为能力编号，另填正整数 `ci_id`。变化开始时该实例必须可用。专项与实例的 `shift` 分别按拆分后对应的方差权重换算。

非空 `ci.schedule` 取代全市场的自动发布和退出。每条记录填写 `agent`、`capability`、`at_seconds`、`action` 和 `ci_id`。同一配对内从 1 开始连续编号。`publish` 使用下一个编号，可用 `source_ci` 指定同配对的可用来源，否则独立新增。手工发布不会自动退出旧版本。`withdraw` 暂时撤下，`resume` 恢复原身份，`retire` 永久退出。每一步都须保留至少一个可用 CI。同一人的同刻操作按配置顺序执行。完整示例见 [ci-lifecycle.yaml](../examples/ci-lifecycle.yaml)。

```sh
./build/fount-workloads all -config examples/ci-lifecycle.yaml -dir output/ci
./build/fount-workloads analyze -dir output/ci -out output/ci/analysis.json
```

单实例、无版本更新的对照可设 `ci: {count_weights: [1, 0, 0], publisher_ratio: 0, residual_share: 0}`。若还需固定服务分值，另设 `quality.dynamic_ratio: 0`，两份手工日程均应为空。

`statistics.report.ci` 内的 `pairs_by_count` 依次统计初始拥有 1、2、3 个 CI 的配对数。`initial` 和 `final_active` 统计初始与窗口末可用实例数。`published` 包括独立新增与后继，`successors` 只计有来源的发布。`actual_publishers` 按实际发布过的智能体去重，`skipped_busy` 统计重叠冲突。`parallel_correlation` 和 `successor_correlation` 按基准潜在水平计算，少于两对或无方差时为 `null`。`mean_successor_logit_gap` 为新旧基准对数几率绝对差的均值，无后继时为 `null`。批量汇总追加 `ci_*` 列。配对时使用 `-same ci_lifecycle` 核对初始数量和状态事件，另加 `quality_initial,quality_published,quality_changes` 核对分值与扰动。`supply` 只检查谁持有哪些能力。

## 完整负载

`workload.json` 的顶层包含 `generator`、`sha256` 和 `workload`。摘要覆盖 Go JSON 编码器对 `workload` 对象的紧凑编码，含结尾换行。它用于检查数据一致性。分步导出时先解码和复算摘要，无需原 YAML。校验器按文件中的参数复算 CI 序列，导出仍然使用原记录。

`workload` 包含格式标识 `fount-next/v5`、生效配置 `config`、实际规模 `size`、能力图 `capabilities`、业务关联 `communities`、参与者 `agents`、实例事件 `ci_events`（无事件时省略）、质量变化 `changes`、根请求 `requests`、分析资料 `analysis` 及统计 `statistics`。`ci_id` 在每个供给配对内从 1 开始。能力、社群、智能体的编号对应各自数组下标。

统计中的 `multiple`、`single`、`outside`、`no_external` 是按计划根请求计数的互斥类别。四项之和等于 `requests`。`self_capable` 单独统计，可以与其中任一类别重叠。`local_services` 与 `related_services` 按实际分配结果统计。

生成器 `0.5.0` 能读取 v1 至 v4 负载并按原格式重导事件。单份配置与批量计划仍使用 `version: 1`，省略的字段会采用当前二进制默认值。例如仅把 `local_ratio` 提高到 1 时，需同时把同一模块的 `related_ratio` 设为 0。请保留负载原件以备重放。

`analysis.agents[i]` 记录个体速率、偏好版本、与服务顺序一致的质量分量，以及按本地请求序号排列的业务阶段、偶发标记、自身能力和初始候选数。`statistics.report` 汇总入口可达的不同依赖数、共享输入、度分布、连通分量、社群组合、供给修复、相关池回退和偏好变化。覆盖按社群、实际目标类别和自身能力分别统计。`by_self` 的下标 0 和 1 分别代表自己不能和能够提供该能力。无样本或无方差的相关系数为 `null`。`quality_by_capability` 比较初始状态与窗口结束前一纳秒各能力的最高、最低对数几率之差及排名位置变化人数。终点同分时沿用初始顺序。已经恢复的临时波动要查看 `changes`。

v5 的 `mean_initial_success` 按初始 CI 平均，`quality_by_capability` 排名采用提供者各可用 CI 的平均对数几率。同组和跨组统计对每项能力仅取首个初始 CI。自 v4 起，`within_group_correlation` 和 `cross_group_correlation` 按同一提供者的潜在专业水平计算，排除能力基线和离散系数。v3 仍按初始对数几率复算。跨版本比较前应确认统计口径。

### 三种相邻同组率

以下计数均在 `statistics.report` 下。每种口径先按发起者分开计数，再汇总分子与分母。`continuity` 中的比例在分母为零时为 `null`。

| 统计序列 | 同组对数 / 相邻对数 | 比例 |
|---|---|---|
| 同一偏好版本的 Any 活跃组，跳过专业请求，无活跃组时不计 | `same_stage_group` / `stage_pairs` | `continuity.any_stage_rate` |
| 本地专业根能力所属组，跳过 Any | `continuity.same_professional_stage_group` / `continuity.professional_stage_pairs` | `continuity.professional_stage_rate` |
| 全部实际根目标，含偶发目标和发起方式切换 | `same_target_group` / `target_pairs` | `continuity.target_rate` |

v4 和 v5 批次的 `summary.csv` 按上表顺序各列出分母和分子。Any 的列名为 `any_stage_pairs` 和 `same_any_stage_group`。旧批次保留原表头。

### 区分专业发起和 Any

自 v4 起，在 `statistics.report.root_origins` 中记录两种发起方式，包括专业比例设为零的场景。

| 字段 | 口径 |
|---|---|
| `target_professional`、`eligible_slots` | 取整后的目标笔数和合格时刻数 |
| `professional`、`any`、`professional_ratio` | 两类实际笔数和专业发起实际占比，无请求时比例为 `null` |
| `any_candidates`、`any_candidate_bins` | 仅按 Any 目标统计的一跳覆盖和四档候选数。校准中的 `actual` 以 Any 请求数为分母 |
| `professional_dependencies` | 每笔专业业务的直接输入按出现次数计数。字段同下文静态供给统计，`composite_services` 在这里是专业根请求笔数 |

顶层 `statistics.report.professional_dependencies` 按持有的复合能力各检查一次。`candidate_bins` 仍统计所有根目标的外部候选，包括其他智能体能否提供同一种专业服务。要了解自主业务能否找到输入，请用 `root_origins.professional_dependencies`。业务统计同时包含两类根请求。

### 核对个人范围和实际请求

- `analysis.agents[i].personal_scope` 保存该请求者的 `core`、`related`、`exploration` 和可选的 `explicit` 能力编号。速率为零的智能体没有这项记录。
- `statistics.report.personal_scope` 中的 `core_size`、`related_size`、`exploration_size` 和 `total_size` 汇总正速率请求者的可选目标数，即使窗口内没有实际请求也计入。总数包括手工例外。`by_kind` 按上述四类统计实际 Any 请求的一跳候选覆盖。个人相关能力有时来自社群常用集合，因此它和 `by_target.related` 的统计范围不同。
- 查看实际请求过的不同能力数时，使用下节的业务统计。关闭个人范围后，负载省略 `personal_scope` 分析字段。

### 读取业务统计

生成后用 `jq '.workload.statistics.report.business' output/demo/workload.json` 查看以下字段。统计只读取已生成的根请求、能力图和对应的初始候选数。

| 字段 | 统计对象及分母 |
|---|---|
| `requesters`、`requests_per_requester` | 至少发起一笔请求的人数和他们的请求笔数分布 |
| `distinct_targets`、`distinct_groups`、`top_target_share` | 每人的不同目标数、不同业务组数和请求次数最多的目标所占比例 |
| `repeat_requests`、`repeat_rate` | 同一人再次请求同一目标的笔数及其占全部根请求的比例 |
| `intervening_requests`、`repeat_seconds` | 每次重复与上一次请求该目标之间的其他请求笔数、相隔秒数 |
| `new_targets_after_first` | 个人首笔之后首次出现的根目标数，按发起者分别计数再求和 |
| `linked_first_targets`、`direct_first_targets` | 首次目标曾是本人早先任务的任意层依赖或直接依赖的笔数。对应的 `linked_first_rate` 和 `direct_first_rate` 均以 `new_targets_after_first` 为分母 |
| `linked_requesters`、`linked_requester_rate` | 至少有一笔关联首次需求的人数及其占 `requesters` 的比例 |
| `linked_candidate_bins` | 关联首次需求中的初始候选数分档，依次为 0、1、2 至 4、至少 5 名 |
| `different_adjacent_pairs`、`shared_dependency_pairs`、`shared_dependency_rate` | 本人相邻且目标不同的请求对数、其中有共同依赖的对数和占比 |
| `entry_requests`、`entry_request_rate` | 入口根请求数及其占全部根请求的比例 |
| `requested_entries`、`entry_coverage` | 被直接请求过的不同入口数及其占全部入口的比例 |
| `requests_by_depth`、`dependency_total`、`mean_dependencies` | 各深度根请求数，每笔根请求可达的不同依赖数之和与均值，包括依赖数为零的根请求 |

分布包含 `count`、`mean`、`p10`、`p50` 和 `p90`。无样本的分布或分母为零的比例记为 `null`。旧版 v3 文件可能没有 `business` 项，新 CLI 可直接重放旧文件。重新生成时，新增统计会改变完整负载及初始化记录中的摘要。部署目录结构不变。

### 社群内专业依赖与一跳候选

`analyze` 对 v3 至 v5 文件输出 `statistics.report.professional_dependencies`，包含全市场和 `by_community` 逐社群统计。旧规则的文件在分析时补算。每个智能体持有的每项专业能力各检查一次，只检查直接输入，重复依赖按不同业务分别计数。

| 字段 | 统计口径 |
|---|---|
| `direct_inputs`、`common`、`related` | 直接输入总数及落在本社群两个集合中的项数 |
| `community_coverage` | 常用和相关两项计数之和除以直接输入总数 |
| `initial_candidates`、`one_hop_coverage` | 直接输入按 `multiple`、`single`、`outside`、`no_external` 分类，前两类之和除以总数为一跳覆盖率 |
| `self_capable` | 自己能提供的输入项数，独立计数，自身不算外部候选 |
| `composite_services`、`fully_covered` | 各智能体持有的复合业务总数，以及其中每个直接输入都至少有一名初始外部候选的业务数 |

分母为零的比例记为 `null`。这些计数与 `candidate_bins` 的根请求统计分开。启用主营组时，批量 CSV 会列出主营组配置及 `professional_*` 计数。

```sh
./build/fount-workloads analyze -dir output/demo | jq '.statistics.report.professional_dependencies | del(.by_community)'
```

## 部署目录

`deploy` 读取已有负载，`all -deploy-dir PATH` 在生成时同步导出。程序在同级临时目录写完再改名，目标必须是新目录。即使使用 `-force`，也不会合并或替换已有部署目录。

| 相对路径 | 读取方和内容 |
|---|---|
| `topology.json` | 部署程序读取 `agents` 和无向 `edges`。每条边仅列一次，未出现在边中的编号仍是有效节点。 |
| `nodes/000000/config.json` | 以节点 0 为例，读取 `id`、初始 `contacts`、本机 `services` 及初始 `cis`（每项含 `capability` 和 `ci_id`，无供给时省略）。服务定义中的输入引用能力编号。编号按六位补零。 |
| `nodes/000000/requests.jsonl` | 运行程序按时投递给节点 0 的根请求。无请求时文件为空。 |

拓扑和配置中的 `sha256` 都指向同一份完整负载。逻辑编号到地址的映射由部署环境提供。节点不需要知道其他节点的服务表、真实质量或偏好。运行程序可统一使用全局事件流，也可单独调度分节点请求并从全局事件读取初始化、实例变更和质量变化。两路请求不可重复投递。

## 完整事件输入

`input-events.jsonl` 以 UTF-8 编码，每行一个对象。完整文件供运行程序装载。调度系统只应接收到测试条件允许的信息。

| kind | 字段与解释 |
|---|---|
| `init` | 首行给出格式、负载摘要、种子、窗口长度 `duration_ns`、智能体与能力数量、结果模型。 |
| `capability` | `id`、`group`、`output`、`depth`、`entry` 和直接输入类型 `inputs`。按编号读取全部定义后再解析引用。 |
| `agent` | `id`、`community`、无向初始联系 `contacts` 和 `services`。v5 每项服务含 `capability` 和初始 `cis` 数组，每个 CI 含 `ci_id` 与 `initial_logit`。v4 及更早格式在服务上直接给出 `initial_logit`。所有参与者均可在本地发起请求。 |
| `ci_publish` | 给出 `at_ns`、`agent`、`capability`、`ci_id` 和新实例的基准 `initial_logit`，不携带来源编号。 |
| `ci_withdraw`、`ci_resume`、`ci_retire` | 以相同的时间和三元身份标识暂时撤下、恢复和永久退出，不重复写分值。 |
| `quality_change` | `at_ns` 时刻，`agent` 按 `scope` 和 `target` 更新自身质量。`agent` 范围覆盖全部服务，`group` 和 `capability` 分别匹配业务组和能力编号。`ci` 范围再匹配 `ci_id`。 |
| `request` | `at_ns`、`agent`、`sequence`、`capability` 和 `origin`。发起者与本地序号组成唯一标识。没有预选提供者、子调用或评价。 |

`origin: professional` 表示在 `agent` 启动本人持有的复合能力 `capability`，所需输入见该能力的 `inputs`。`origin: any` 表示通过本地 Any 请求 `capability`，即使本机也有这项能力仍按 Any 处理。从 v4 起每笔请求都标明 `origin`。旧负载缺少该字段时按 Any 处理，重导时保留原样。完整事件、仅根事件和逐节点请求使用相同字段。下游程序须支持 v5 的实例数组和生命周期事件才能重放新负载。

初始化记录先于时间线。事件时间为从 0 起算的整数纳秒，起点包含在窗口内，终点不包含。同一时刻按文件顺序先处理 CI 事件，再处理质量变化，最后按发起者编号、本地序号处理根请求。`events -roots-only` 只保留上述请求行，须另行装载市场和质量计划。

每个 CI 从自身 `initial_logit` 开始叠加适用的 `delta_logit`，包括发布前已开始且当前仍有效的共享变化。撤下期间时钟照常推进。`step` 立即生效并保持，`ramp` 在 `duration_ns` 内线性增至完整增量后保持，`temporary` 只在起始时刻至结束时刻的左闭右开区间内生效。结束点由持续时间确定，无需额外恢复记录。把实际开始自身工作时的对数几率 $z$ 转换为 $1/(1+e^{-z})$，再按该概率抽取一次合格结果。运行时抽样独立于负载生成，不改变后续事件。

## 批量计划

批量计划使用单独的 YAML 文件。下面的计划还引用同目录的 `base.yaml`，其最简内容是 `version: 1`。

```yaml
version: 1
name: market
base: base.yaml
seeds: {start: 0, count: 3}
scenarios:
  - name: reference
  - name: stable
    override:
      quality: {dynamic_ratio: 0}
matrix:
  agents: [100, 1000]
  demand.persistence: [0.1, 0.75]
outputs: [analysis, events]
```

- `base` 可省略。相对路径从计划文件所在目录解析。每个场景先覆盖基础配置，再应用矩阵中的值，最后设置种子。模块内按字段覆盖，数组整体替换。未给出的字段按单份配置的规则取默认值，显式指定的扩张指数优先于模式预设。
- `seeds.count` 必须为正。`start` 默认为 0，连续取值，不能超过无符号 64 位范围。不要在场景或矩阵里另设 `seed`。
- `name` 默认取计划文件名去掉扩展名。省略 `scenarios` 时使用 `default`。场景名必须唯一，可以用英文字母、数字、下划线，以及非首位的点和连字符。`override` 用单份配置的嵌套写法。
- `matrix` 可省略。按字段名升序展开笛卡尔积，每个字段按所列顺序取值。数组参数的写法例如 `quality.weights: [[0.2, 0.3, 0.5], [0.6, 0.2, 0.2]]`。上例每个场景有四组参数，每组用三个种子，共 24 份负载。
- 每次都保存完整的 `config.yaml` 和 `workload.json`。省略 `outputs` 时只保存这两份文件。`analysis`、`events`、`deploy` 分别追加 `analysis.json`、`input-events.jsonl` 和 `deployment/`。逐节点导出会产生大量小文件，也可只对选中的负载另行执行 `deploy`。

在 `matrix` 中加入 `demand.professional_ratio: [0]` 和 `demand.personal_scope: [[], [8, 4, 2]]` 可以对比纯 Any 请求在个人范围受限和不受限时的差异。启用个人范围的批次在 `summary.csv` 末尾追加个人范围上限、各类请求数和缺失数，以及 `distinct_mean`、`groups_mean`、`top_share_mean`。关闭个人范围的行中，相应字段留空。

使用仓库中的[示例](../examples/batch.yaml)运行以下命令。该示例只有一个矩阵字段，共 12 份负载。

```sh
fw=./build/fount-workloads
dir=output/paired
"$fw" batch -config examples/batch.yaml -dir "$dir" -dry-run
"$fw" batch -config examples/batch.yaml -dir "$dir" -jobs 2
"$fw" validate -dir "$dir"
"$fw" analyze -dir "$dir" -out "$dir/recomputed.csv"
cmp "$dir/summary.csv" "$dir/recomputed.csv"
"$fw" batch -config "$dir/batch.yaml" -dir "$dir" -resume
```

`-dry-run` 只展开并检查配置，不创建目录。依赖抽样结果的约束仍可能在生成时失败。首次生成要求新目录或空目录。`-jobs` 控制同时处理的负载数，默认 1。批量目录保存展开前的 `batch.yaml`、可选的 `base.yaml` 和 `manifest.json`。每个场景从 `case-0001` 编号，`seed-000000` 表示实际种子 0。清单按计划顺序记录相对路径、配置摘要、完整负载摘要、重放摘要、可选导出的合并摘要和状态。

自 v4 起，每个清单条目都有两份配置摘要。`config_sha256` 对应生效参数，`config_file_sha256` 对应归档的 `config.yaml` 原始字节，后者在展开计划时就计入 `plan_sha256`。即使只改空格，也会使校验、分析和续跑失败。要调整参数，请复制到新目录。v3 批次沿用原有摘要规则，无法追溯原 YAML 的逐字节完整性。

每份负载在临时目录写完后整体发布。`pending` 尚未确认，`complete` 已完成，`failed` 附带失败原因。其他组合继续执行，任何失败都会使批次返回非零。只有全批成功才更新 `summary.csv`，失败后要先看清单，旧汇总可能仍在。不要用多个进程同时写同一目录。

`-resume` 要求同一二进制、相同批次名、组合顺序、生效配置和导出选项，可以调整 `-jobs`。若整个组合目录缺失，程序重新生成并核对已有摘要。若目录存在但清单尚未确认，则重建预期摘要后再比对。已存在的文件损坏或缺失时保留现场并报错，从备份恢复或改用新批次目录。只读校验和重新导出单份负载无需原二进制。

## 比较两份负载

```sh
a="$dir/cases/reference/case-0001/seed-000000"
b="$dir/cases/stable/case-0001/seed-000000"
"$fw" analyze -dir "$a"
"$fw" validate -dir "$b" -against "$a/workload.json" \
  -same workflow,topology,supply,quality_initial,quality_factors,root_schedule,root_targets
```

单份用 `-dir` 或直接给出 `-workload FILE`。`validate -against FILE` 默认比较 `replay`。`-same` 可以指定逗号分隔的多项，任何一项未知、缺失或不同都会报错。上例特意允许质量变化计划不同。`workload` 比较文件内的 `sha256`，其余名称见分析 JSON 的 `digests`。

`validate -dir` 遇到批量清单时检查计划、每份负载及所选导出，并将复算结果与 `summary.csv` 逐字节核对。`analyze -dir` 同样检查各次输入，直接从负载生成新表，不读取旧汇总。二者都拒绝未完成的批次。单份分析的 `statistics_source` 区分 v3 至 v5 复算结果和早期版本的存档统计。`warnings` 列出覆盖校准的实测偏差和专业发起名额不足的情况。`root_schedule` 只比较发起者、序号和时刻，`root_targets` 同时比较目标和发起方式。

含混合发起的批次在 `summary.csv` 追加 `target_professional`、`eligible_slots`、`professional_roots`、`any_roots`、`any_outside` 和 `root_*` 输入计数。纯 Any 行的专业笔数为 0，未测量的合格时刻和专业输入列留空。

汇总表每行对应一次生成。`outside_rate` 的分母是全部根请求，`local_miss`、`related_miss`、`other_miss` 分别配合同类的 `*_requests` 使用。`linked_rate` 为 `linked / first`，`first` 不含每人的首笔请求。`used_entries / entries` 衡量入口覆盖率。比例分母为零时留空，未校准的 `coverage_within_tolerance` 也留空。按种子合并请求时先加总分子和分母，再求比例。
