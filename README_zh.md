# Fount Workloads

[English](README.md) · 简体中文

Fount Workloads 是用 Go 编写的命令行工具，用于生成可重复使用的智能体网络负载。它生成初始拓扑、能力依赖图、服务变化和根请求。不同系统可以重放同一份负载，自行发现服务、选择提供者并执行后续调用。

## 生成第一份负载

在仓库根目录使用 Go 1.25 或更高版本构建。默认配置已编入可执行文件。

```sh
make build
./build/fount-workloads all -dir output/demo
./build/fount-workloads validate -dir output/demo
```

没有安装 Make 时，可直接运行 `go build -trimpath -o build/fount-workloads ./cmd/fount-workloads`。运行 `make check` 可检查代码格式、执行 `go vet` 并在测试时检测数据竞争。`make clean` 只删除可执行文件。

默认配置生成 1,000 个智能体和 100 种能力，在 60 秒内安排 12,000 笔根请求。校验成功后，命令行会显示负载和重放输入各自的摘要。

| `output/demo` 下的文件 | 用途 |
|---|---|
| `config.yaml` | 修改参数，生成新负载 |
| `workload.json` | 保存完整负载，包括生效配置、统计数据和校验摘要 |
| `input-events.jsonl` | 载入初始状态，按顺序重放事件 |

想看一个小规模的例子，可以运行[八节点配置](examples/market.yaml)。这个例子直接指定了网络连接和六种能力。市场调研和采购评审都需要价格分析，价格分析又需要获取报价。

```sh
./build/fount-workloads all -config examples/market.yaml -dir output/eight -deploy-dir output/eight/deployment
./build/fount-workloads analyze -dir output/eight -out output/eight/analysis.json
```

## 修改配置并分步生成

```sh
./build/fount-workloads init -dir output/custom
# 编辑 output/custom/config.yaml 后继续。
./build/fount-workloads generate -dir output/custom
./build/fount-workloads events -dir output/custom
./build/fount-workloads events -dir output/custom -roots-only -events output/custom/roots.jsonl
```

用 `-config`、`-workload` 和 `-events` 分别指定文件路径。`all` 会沿用已有配置。要覆盖已生成的文件，可以加 `-force`。`init -force` 会将配置重置为默认值。

也可以把下面的配置保存为 `custom.yaml`，运行 `./build/fount-workloads all -config custom.yaml -dir output/network`。省略的字段沿用[默认值](internal/config/defaults.yaml)。

```yaml
version: 1
seed: 42
agents: 32
duration_seconds: 30
demand:
  rate_mode: per_agent
  requests_per_second: 2
  professional_ratio: 0.6
```

`professional` 表示发起者在本地启动自己提供的复合能力。`any` 表示通过本地请求入口发起对某项能力的请求。上例将专业业务发起比例设为 60%。如果持有复合能力的智能体没有足够的请求，程序会报告差额，其余请求由 Any 发起，每个人的请求时刻保持不变。

## 重放事件与逐节点部署

事件流以 `init`、`capability` 和 `agent` 记录开头。`at_ns` 是从运行起点算起的纳秒数。同一时刻先处理实例变更，再处理质量变化，最后发起请求。负载提供计算服务成功概率所需的参数，实际结果由运行程序抽样，业务方负责验收。

默认情况下，每个提供者的同一种能力有 1 至 3 个初始实例。用 `agent`、`capability` 和 `ci_id` 共同标识一个实例。[生命周期示例](examples/ci-lifecycle.yaml)演示如何发布、暂时撤下、恢复和永久退出实例。[覆盖率示例](examples/coverage.yaml)演示如何调整 Any 请求的初始候选数分布。

```sh
./build/fount-workloads deploy -dir output/demo
```

读取 `deployment/topology.json`，把逻辑编号映射到实际主机。每个节点读取自己的 `nodes/000000/config.json`，获取初始联系人和服务信息。根请求可以从各节点的 `requests.jsonl` 调度，也可以从全局事件流统一调度，两种方式只能选一种。实例和质量变化仍从全局事件流读取。部署目录必须是新目录，加 `-force` 也不能覆盖。

## 批量生成与续跑

```sh
./build/fount-workloads batch -config examples/batch.yaml -dir output/batch -dry-run
./build/fount-workloads batch -config examples/batch.yaml -dir output/batch -jobs 2
./build/fount-workloads validate -dir output/batch
./build/fount-workloads batch -config output/batch/batch.yaml -dir output/batch -resume
```

[批量示例](examples/batch.yaml)将两种网络规模、三个种子和两种质量设置组合成 12 份负载。`manifest.json` 记录每份负载的生成状态，`summary.csv` 汇总统计结果。[小规模计划](examples/small-markets.yaml)覆盖 16、32 和 64 个智能体，并导出逐节点文件。

续跑时使用同一份可执行文件，保持批次文件不变。运行 `./build/fount-workloads validate -workload A.json -against B.json` 可核对两份负载的重放输入。生成器 0.5.0 写入 `fount-next/v5`，也能校验 v1 至 v4 的负载并按原格式导出事件。

[配置参数与文件格式](docs/configuration_zh.md) · [MIT 许可证](LICENSE)
