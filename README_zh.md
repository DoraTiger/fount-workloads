# FOUNT 合成工作负载

[English](README.md) · 简体中文

Fount Workloads 根据 YAML 配置生成合成工作负载。配置文件定义能力依赖、供应者、节点连接和请求规则。生成器输出网络配置以及各节点的请求、发布和撤回事件。

## 快速开始

下载并解压仓库，在仓库根目录打开终端。用 `python --version` 检查 Python 版本，需要 3.10 或更高版本。如果本机的 Python 命令是 `python3` 或 `py`，把下文命令中的 `python` 换成对应名称。首次使用时运行下面的命令安装依赖。

```sh
python -m pip install .
```

| 步骤 | 命令 | 输入与输出 |
| --- | --- | --- |
| 1. 准备参数 | `python generate_param.py` | 编辑生成的 `output/params.yaml`，也可以直接选用示例，如 [graph.yaml](examples/graph.yaml)。 |
| 2. 生成工作负载 | `python generate_workload.py` | 读取 `output/params.yaml`，将能力和节点事件写入 `output/corpus.json`，将邻居和行为写入 `output/network.json`。使用示例时传入对应的 YAML 路径。 |
| 3. 导出逐节点事务 | `python generate_transaction.py` | 读取 `output/` 里的工作负载，将每个节点的配置和有序事件流写入 `output/transactions/`。 |

如果想改某项能力的供应者，或调整某个节点的请求顺序，可以在第 2 步生成负载前[展开图或分组规则，编辑具体配置](docs/configuration_zh.md#第二步调整具体分配生成工作负载)。

按默认设置依次运行三条命令，然后打开 `output/transactions/node-p000/events.jsonl`。其中有八行包含 `"kind":"request"`。节点 `p000` 对 `k003` 和 `k007` 各请求四次。全网 16 个节点，每个节点每秒发起 2 笔，4 秒共 128 笔根请求。

要把请求窗口延长一倍，将 `output/params.yaml` 中的 `seconds: 4` 改为 `seconds: 8`，然后重新生成负载并导出事件。

```sh
python generate_workload.py --override
python generate_transaction.py --override
```

## 使用示例配置

将 YAML 文件和输出目录传给生成器。下面的命令使用[文档服务目录](examples/open-market/document-market_zh.md)，将请求窗口设为 10 秒。`--set` 只影响本次生成，原文件保持不变。

```sh
python generate_workload.py examples/open-market/document-market.yaml output/documents --set seconds=10
python generate_transaction.py output/documents
```

## 查看输出

在 `output/documents/` 下，`corpus.json` 保存能力依赖、质量参数和节点事件，`network.json` 保存邻居列表和行为设置。导出的 `transactions/` 目录包含以下文件。

| 文件 | 内容 |
| --- | --- |
| `node-p000/node.json` | 节点 `p000` 的配置，含邻居、行为、能力契约和质量参数 |
| `node-p000/events.jsonl` | 该节点按本地顺序排列的事件，每行一个 JSON 对象。发布和撤回时间 `at_ns` 的单位是纳秒 |
| `input-events.jsonl` | 按节点编号依次拼接的全部本地事件流 |

运行 `python analyze_workload.py output/documents` 可查看节点数、依赖深度、请求数和版本事件数。加 `--json` 可输出机器可读的摘要，其中包含每项能力的请求数。

## 文档

- [按生成模式选择示例](docs/reference-inputs_zh.md)
- [配置字段和命令行参数](docs/configuration_zh.md)
- [能力依赖、请求分配与质量模型](docs/workload-model_zh.md)
- [多业务服务目录](examples/open-market/README_zh.md)和[文档服务目录](examples/open-market/document-market_zh.md)

## 许可证

[MIT 许可证](LICENSE)
