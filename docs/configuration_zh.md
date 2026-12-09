# 工作负载配置指南

[English](configuration.md) · 简体中文

## 第一步：选择或生成参数，修改生成规则

从表中选一份 YAML，可以直接运行，也可以复制一份，按最后一列修改。

| 想调整什么 | 示例 YAML | 改哪些字段 |
| --- | --- | --- |
| 能力依赖图和各节点的请求比例 | [graph.yaml](../examples/graph.yaml) | `graph` 设置能力数、依赖深度和供应者数量，`requests` 设置各调用方的请求目标和权重。 |
| 组内供应者位置与请求目标 | [groups.yaml](../examples/groups.yaml) | `groups.provider_sets` 指定组内位置，`groups.capabilities` 定义能力，`groups.demand.phases` 设置各阶段的请求目标。 |
| 版本发布与撤回 | [market.yaml](../examples/market.yaml) | `market.first_release_seconds` 设置首次换版时间，`cycle_seconds` 和 `overlap_seconds` 分别控制换版间隔与版本重叠时间。 |
| 同一负载下的诚实、互相背书和随机报告三种行为 | [behavior.yaml](../examples/behavior.yaml) | 可用 `target_markets` 列出目标市场的编号，用 `report` 调整随机报告。 |
| 服务目录里的供给与需求 | [market.yaml](../examples/open-market/market.yaml)、[document-market.yaml](../examples/open-market/document-market.yaml) | `services` 描述能力依赖和供给，`demand` 控制需求，`malicious.share_bp` 设置作恶节点占比。 |

想自己设计能力图时，运行 `python generate_param.py`，然后编辑生成的 `output/params.yaml`。用 `python generate_param.py --full params-full.yaml` 可以导出带注释的全部内置设置。

## 第二步：调整具体分配，生成工作负载

将第一步选好的 YAML 传给生成器。例如，`python generate_workload.py examples/graph.yaml output/graph` 把节点事件写入 `output/graph/corpus.json`，把网络配置写入 `output/graph/network.json`。如果使用第一步生成的 `output/params.yaml`，直接运行 `python generate_workload.py` 就会读取这份配置，把负载写入 `output/`。要临时调整某个字段，在命令末尾加 `--set 字段=值`。

要指定某项能力的供应者或改一笔请求，可以直接编辑下面的示例，也可以先把自己的生成规则展开成同样格式的 YAML。

| 想具体改什么 | 示例 YAML | 在哪里改 |
| --- | --- | --- |
| 哪些节点供应一项能力、某个调用方循环请求哪些能力 | [services.yaml](../examples/services.yaml) | 改 `services.<名称>.providers` 或 `demand[].cycle`。 |
| 单笔请求、版本发布或网络设置 | [explicit.yaml](../examples/explicit/explicit.yaml) | 在 [chain.yaml](../examples/explicit/chain.yaml) 改节点事件，在 [chain-network.yaml](../examples/explicit/chain-network.yaml) 改邻居或行为设置。运行时传入 `explicit.yaml`，复制示例时把这三个文件放在同一目录。 |

如果要沿用第一步自己设定的规则，可以先展开那份 YAML。图参数会展开成供应者和调用方请求循环，分组规则会展开成逐笔事件和网络配置。以能力图为例：

```sh
python generate_param.py output/resolved.yaml --from-file examples/graph.yaml
# 在 output/resolved.yaml 中修改供应者名单或调用方的请求循环。
python generate_workload.py output/resolved.yaml output/graph-edited
```

## 第三步：导出逐节点事件

运行 `python generate_transaction.py` 时，传入第二步生成的工作负载目录。上例的命令是 `python generate_transaction.py output/graph-edited`，每个节点的 `node.json` 和 `events.jsonl` 都在 `output/graph-edited/transactions/` 下。

如果改的是展开后的 YAML，直接用这份文件重新生成负载，再导出事件。如果改的是上层规则，先重新展开。要覆盖某条命令已有的输出，在这条命令末尾加 `--override`。

## 文档市场参数

[文档市场示例](../examples/open-market/document-market_zh.md)将下列设置放在 YAML 顶层。直接运行 `generate_workload.py` 时，可以用 `--set 字段=值` 临时覆盖设置。

| 设置 | 控制内容 |
| --- | --- |
| `nodes`、`tps`、`seconds` | 节点数、每节点每秒根请求数、请求窗口。用 `--set nodes=128` 可相对配方等比例缩放联系边数和各项能力的初始供应者数。 |
| `seed`、`topology.edge_count`、`topology.skew` | 示例生成含 232 条无向边的连通图。倾斜度控制不同节点被抽为邻居的权重。 |
| `services.<名称>.requires`、`contract`、`providers` | 分别设置直接依赖、契约和供方数。复合能力的每个提供者都能从邻居获得所需输入。 |
| `placement` | 省略时采用 `coverage`，把供方数作为下限，按调用方的需求和能力依赖在邻居中补足供给。示例显式选用 `fixed`，严格按各项能力的供方数分配，根请求可在运行时发现其他供方。 |
| `demand.max_interests`、`entry_weights`、`mean_session_seconds` | 每个节点抽取 1–3 个常用业务入口。权重越大，入口越容易入选。每次会话开始时，节点从中选一个入口，会话时长按平均 4 秒抽取。 |
| `demand.component_share`、`standalone_share` | 每笔请求以 0.25 的概率选当前入口依赖路径上的组件，以 0.10 的概率选该节点的独立叶子能力，其余请求发给入口自身。若入口没有下游，抽到组件时仍请求入口。 |
| `quality.mean_bp`、`scale_bp`、`loading` | 前两项按基点设置质量的均值和波动尺度。100 个基点等于 1 个百分点。`loading` 控制供应者共享质量因子的权重，各项服务可单独设置。 |
| `versions.mean_interval_seconds`、`overlap_seconds` | 每个供应者的每项能力分别抽取发布间隔，示例均值为 120 秒，设为 0 可关闭换版。新版发布 2 秒后撤回旧版。 |
| `versions.declared_share`、`change_sd_bp` | 每个新版以 0.6 的概率声明前驱。其质量围绕该供应者的**初版质量**抽样，标准差为 500 基点，取整后限制在 0–10000。 |
| `versions.ranking` | `original` 使用初版质量作为各代基准。`alternating` 在偶数代改用初版排序中相反名次的质量，再加上原有的质量扰动。并列名次取对应质量的平均值。 |
| `malicious.seed`、`share_bp`、`corrupt_output_bp`、`endorse_allies` | 角色种子决定节点顺序，入选人数为“节点总数 × `share_bp / 10000`”向下取整。示例为入选节点配置 80% 的输出损坏概率和同伙名单。 |

### 调整供给、需求与运行规模

采用 `fixed` 时，先确定联系图、需求热度、能力名额和依赖，再在已有节点间分配名额。种子给出每节点的初始名额数和同契约能力的共同供方数。分配器先保留这两项。原节点容纳不下依赖时，可以互换节点的名额数。若抽样得到的分布本身不可行，则寻找迁移名额最少的解。每项能力的总名额和拓扑始终固定。连这两个条件与执行依赖也无法兼容时，生成器会报告配方不可行。

在 `services` 中增删具名能力及其依赖。在 `demand.targets` 中可列出允许直接请求的能力，如 `[document_index, field_extract]`。省略时，整个目录均可直接请求。停止某类根需求后，该能力仍可供复合服务调用。运行中的变化由下列可选配置生成。

```yaml
changes:
  capabilities: {period_seconds: 20, reserve: 6, add: 1, remove: 1}
  demand:       {period_seconds: 15, reserve: "20%", add: 2, remove: 2}
  quality:      {period_seconds: 5, amount: "10%", delta_bp: 500}
```

| 配置 | 抽样对象与效果 |
| --- | --- |
| `capabilities` | 从目录预留 6 类尚未上线的能力。每 20 秒从预留池首次上线 1 类，从原有在线类型中永久退役 1 类。预留池用尽后新增数为零。整类退役会撤回它的全部版本，同时结束针对该类型的根需求。每个在供的上层能力都保有执行所需的下游。 |
| `demand` | 从允许直接请求的能力类型中预留 20%。每 15 秒启动 2 类根需求、停止 2 类。仍有需求且在线的目标按节点的业务偏好获得请求。单个短窗口内，某类需求可以一次都没被抽中。 |
| `quality` | 每 5 秒从在供的「供方、能力」组合中抽取 10%，改变它们的私有成功概率。500 基点相当于 5 个百分点。偏移相对版本标称质量计算，持续到该组合下次被抽中。该变化不发布新版本。 |

同一能力换版时，即使新版本发布和旧版本撤回发生在同一时刻，针对这类能力的根请求序列也保持连续。只有整类退役才结束该类型的正常需求。若要专测旧客户端在退役后继续发出的请求，可在显式事件配方中保留这些请求。

`reserve` 的百分比以初始池为分母，`add`、`remove` 分别以周期开始时的未启用数、已启用数为分母，`amount` 以该时刻在供的组合数为分母。百分比向下取整，绝对数最多取满对应池。省略 `add` 或 `remove` 表示该方向不变。各周期只在请求窗口结束前触发。预留池按最长生成时长确定。例如上面的 120 秒负载在第 20、40、60、80、100 秒各引入一个新的类型，共需 5 类。正 TPS 需要每个时段至少有一类已上线、有需求权重的目标。启用私有质量波动时，初版质量固定，各次换版的标称质量会保留允许的上下波动空间，使任一版本的实际概率都在 0–100% 之间。

调整 `tps` 改变每节点每秒的根请求笔数，业务变化和发布仍按秒计时。延长 `seconds` 会追加请求和变化，原窗口内的事件保持相同。调整 `nodes` 时，生成拓扑的边数和各类供方数按原配方等比缩放并取整，每项至少一名供方；目录中的能力种类数不随之增加。显式列出的边按原名单使用。同时指定 `--set nodes=128 --set services.field_extract.providers=14` 时，14 就是目标规模下的准确名额。各节点的输入由 `generate_transaction.py` 导出；如需逐项审阅或编辑，可先用 `generate_param.py --from-file` 展开配方。

### 怎样选种子

`seed` 控制联系网络、请求、供应者、质量和发布时间的抽样。种子是字符串，数字需加引号，如 `seed: "42"`。如需重建相同的供方分配，请一并记录配置文件、生成器和求解器的版本。

`malicious.seed` 单独决定节点的入选顺序。`malicious.share_bp` 决定从序列开头选取多少个节点。

## 怎样阅读 YAML

YAML 用缩进表示字段的层级。通用图配方的字段结构如下。

```text
nodes, seed              → 节点总数和可复现的随机抽样
graph
  capabilities           → 全图有多少项能力
  roots, depth, branches → 能力之间怎样依赖
  shared_downstream      → 多个父节点能否共享下游能力
  providers              → 每项能力由多少个节点提供，在哪些节点中选
tps, seconds             → 每个节点在窗口内的请求总数
requests
  capabilities, weights  → 请求哪些能力，各占多少
  by_node                → 对个别节点调整目标或权重
network                  → 初始邻居和行为配置
```

`graph.capabilities` 是全图的能力数，`requests.capabilities` 指定单个节点请求哪些能力，或从全图中抽取几项。例如，图中有 12 项能力，每个节点选两项，在八笔请求中按 3∶1 分配，两项能力就分别收到六笔和两笔。命令行用完整路径指定字段，如 `--set graph.depth=3`。命令行的值优先于参数文件，参数文件的值优先于内置默认值。

## 通用图参数

### 节点与请求量

```yaml
nodes: 16
seed: s01
tps: 2
seconds: 4
```

16 个节点各自以每秒两笔的速率发起请求，每节点在窗口内共有八笔根请求。种子用于复现能力图、供应者分配和节点需求。

### 能力图与供应者

```yaml
graph:
  capabilities: 12
  depth: 3
  branches: 3
  roots: 2
  shared_downstream: true
  providers: 2
```

`capabilities` 决定能力数。编号从 `k000` 开始；缩减能力数时，应同步检查 `requests.by_node` 中明确指定的编号，例如默认配置中的 `k007`。

`roots` 是没有入边的源能力数。`depth` 是全图最长依赖路径的边数，其他链可以更短，源能力也可能独立存在。`branches` 限制每项能力的直接下游数量。设置 `shared_downstream: false` 时，每个源能力对应一棵独立的树；再设 `branches: 1` 即得到多条独立链。启用共享后，只要父节点还有空余分支，就可以连接下一层相同的下游能力，包括其他树中的能力。节点发起的根请求可以指向源能力、中间能力或叶子能力。

`providers` 决定每项能力的供应者数量。例如 `providers: {count: 2, pool: [p003, p007, p010]}` 表示从指定的三个节点中选两个。每项能力只有一个供应者时，相邻层交替从两个节点池中分配，使每项依赖都能由另一节点提供。

### 逐节点根需求

```yaml
requests:
  capabilities: 2
  weights: [3, 1]
  by_node:
    p000: {capabilities: [k003, k007], weights: [1, 1]}
```

`capabilities` 可以填数量，也可以按顺序列出能力 ID。填数量时，生成器为每个节点分别抽取这么多项不同的能力，默认抽两项。填列表时，节点直接请求列出的能力。

`weights` 的顺序与目标能力的顺序一致。默认权重是 `[3, 1]`，多数节点会把八笔请求中的六笔发给第一项能力，两笔发给第二项。权重可以是小数。某项权重为零时，节点跳过该目标。设为 `weights: null` 时，各项目标平分请求。

`by_node` 覆盖指定节点的部分字段，其他字段继承公共设置。显式给出的 `by_node` 映射整体替换内置的特殊节点配置；写 `by_node: {}` 表示全部节点都采用公共设置。上例中，`p000` 对 `k003`、`k007` 各请求四次。若某个节点的目标数量发生变化，需给出与之等长的权重列表，或用 `weights: null` 均分。

生成器用最大余数法将份额转换为整笔请求。例如八笔请求的权重为 `[7, 3]` 时，最终分配为六笔和两笔；很小的正权重也可能分到零笔。生成器打乱请求循环的顺序，并可将循环写入展开后的 YAML。供应者分配使用独立的随机流。

## 展开后的负载 YAML

若想在生成事件前查看具体依赖边、供应者 ID 和请求循环，运行 `python generate_param.py resolved.yaml --from-file params.yaml`。再运行 `python generate_workload.py resolved.yaml generated/resolved` 即可使用展开后的配置。

- `nodes` 可以填写数量（编号从 `p000` 开始），也可以列出节点名称。
- `services` 的键是能力名。可选字段 `requires` 可以是一个下游 ID 或一组下游 ID。有多下游分支时，输出使用 `peer-events.v2`，为每项能力保存依赖列表；每项能力至多有一个下游时沿用 v1 的标量编码。
- `providers` 直接列出节点时，供应者身份固定。填写 `{count: 2, pool: [p001, p002, p003]}` 表示在候选节点中不放回抽取两个。省略候选池可从全体节点抽样；每项能力使用按名称区分的随机流。
- `demand` 的每条记录以相同的列表或数量语法指定 `callers`，用 `cycle` 列出循环请求的根能力。每名调用方使用一份计划，循环发起 `tps × seconds` 笔请求。
- 每名入选供应者在零时刻为其能力发布一个版本。可用 `quality_bp` 指定版本质量，否则根据 `market.mean_bp`、`market.scale_bp` 和该能力的 `loading` 计算；后者默认取 `market.loading`。
- 默认网络中所有节点两两相连。要生成稀疏网络，可以在 `network.topology.edges` 中列出边，或设置 `edge_count` 和 `skew`。对于复合能力的每项依赖，供应者都需要有能提供该能力的邻居。分配结果不满足这个条件时，生成器会报错。根请求可以指向没有可达供应者的能力。相同的种子可以复现同一份分配。

## 分组能力族

当供应者位置和调用方可访问的市场都遵循重复的组内布局时，可使用 `mode: groups`。参见[分组示例](../examples/groups.yaml)。

1. **确定谁供应。** `groups.size` 指定组大小，组内每个节点分别作为一个市场的起点。`provider_sets` 中的偏移量零表示起点节点，正偏移量沿组内顺序前进，到组尾后回绕。`qualities_bp` 按偏移量逐个分配质量。设置 `shuffle_qualities` 后，每个市场打乱一次质量档位，同一集合上的所有能力族共用相同分配。
2. **确定发布什么、何时发布。** `capabilities` 中每个条目声明能力族、供应者集合和首次发布时间 `publish_at`（秒）。`requires` 指定同一市场中的一个或多个下游能力族，`contract` 指定沿用哪个能力族的契约。可选的 `repeat_every` 让原供应者按该间隔发布下一代能力。时间从窗口开始计算。
3. **安排各节点请求。** 在 `demand` 中，`markets: without_own_supply` 选取调用方在本组中没有供应角色的市场，`all` 选取组内所有市场。`shuffle_every_rounds` 指定每隔几轮重排访问顺序，零表示保持顺序。每个阶段从 `from_seconds` 开始，在选中的市场请求 `target` 能力族。`switch_delay` 给出后续各代发布到需求切换的延迟，`tag_rounds` 将该阶段最初指定的若干轮标记为目标请求。

在分组示例中，`p000` 提供 `preview0`，它依赖的 `image0` 由组内偏移量为 1 和 2 的 `p001`、`p002` 提供。运行 `python generate_param.py resolved.yaml --from-file examples/groups.yaml` 可查看展开后的节点事件。

## 参考市场与显式事件

市场配方按以下关系展开：

```text
nodes / group_size          → 划分节点组
组内位置                     → 每个市场的中间服务提供者和叶子供应者
qualities_bp                → 叶子供应者数量及质量档位
节点在市场中的供应位置         → 每个调用方可访问哪些市场
warmup_seconds × tps        → 每个调用方预热期间发起的复合请求数
change 与发布时间设置         → 后续发布和请求哪项叶子能力
```

### 市场输入

取 `mode: market` 或 `mode: behaviors`，设置 `nodes`、`tps`、`seconds` 和 `seed`。

### 市场布局

在 `market` 中设置 `group_size`、递增的 `qualities_bp`（每个叶子供应者一档）及可选的 `markets_per_caller`。`intermediate_roles` 按顺序列出 `a` 和 `c` 之间的中间能力。每组需容纳一名中间服务提供者、每个中间角色各一名供应者、每档质量各一名叶子供应者，以及至少一名可发起请求的节点。各角色占据连续的组内位置，按节点顺序循环。质量洗牌改变档位归属，供应者身份由位置决定。节点总数须为组大小的整数倍。

### 洗牌与随机种子

在 `market` 中，可分别用 `quality_seed`、`demand_seed` 覆盖顶层 `seed`，控制质量分配和访问顺序。设 `shuffle_qualities: false`，质量按递增顺序分给环形排列的供应者。`shuffle_every_rounds` 默认是 1；正值表示第一轮前洗牌，随后每隔指定轮数再洗牌，零表示保持初始顺序。

### 质量与版本发布时间

在 `market` 中以 `change` 选择 `stable`、`capability`、`version` 或 `quality`。用 `reverse_ranking` 控制排名反转，用 `broker_quality_bp` 和 `mean_bp` 设置中间服务质量和画像均值。`warmup_seconds`、`cycle_seconds`、`overlap_seconds` 分别控制预热、变化间隔和版本重叠时间。`drift_horizon_seconds` 将质量计划至少延长至指定时间。新旧版本重叠和质量反转可以分别设置。

在 `mode: market` 中，`first_release_seconds` 指定首次发布后继版本的时间，`switch_delay_seconds` 指定新一代同契约能力发布后多久切换需求。两者均默认取 `warmup_seconds`。`target_requests` 控制预热后有多少笔需求带目标标签，每节点请求总数仍是 `tps × seconds`。

### 网络

在 `network` 中，`topology` 设置初始连接，`malicious` 设置节点行为。抽样连边时设置 `edge_count` 和 `skew`。`shuffle_nodes` 默认开启，关闭后，按节点排序分配连边抽样用的度排名。`behaviors` 模式要求初始网络未指定作恶节点。

### 节点行为设置

`target_markets` 可以显式指定市场编号，省略时每组选一个。每个选中的中间服务提供者与其初始质量最低的供应者配对。显式配对决定 `endorse` 中的同伙名单，改变 `endorsement_seed` 不会重新配对。`report_seed` 派生各节点的报告种子；`report.numerator`、`denominator` 和 `limit` 指定随机报告的概率分子、分母和上限。

### 显式事件

使用 `mode: explicit`，通过 YAML 映射或文件路径提供 `corpus` 和 `network`。这种配置可自定义依赖链、质量载荷、角色分配和每个节点的事件顺序。
