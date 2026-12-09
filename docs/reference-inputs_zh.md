# 按生成模式选择示例

[English](reference-inputs.md) · 简体中文

在仓库根目录执行以下命令。使用其他示例时，替换 YAML 路径并指定新的输出目录。

```sh
python generate_workload.py examples/groups.yaml output/groups
python generate_transaction.py output/groups
```

| `mode` | 示例文件 | 用途 |
| --- | --- | --- |
| `graph` | [graph.yaml](../examples/graph.yaml) | 生成能力依赖图，按权重分配各节点的请求。 |
| `services` | [services.yaml](../examples/services.yaml) | 指定供应者和循环请求序列。 |
| `explicit` | [explicit/explicit.yaml](../examples/explicit/explicit.yaml) | 分别从文件读取具体事件和网络连接。 |
| `groups` | [groups.yaml](../examples/groups.yaml) | 按组内相对位置分配供应者。 |
| `market` | [market.yaml](../examples/market.yaml) | 安排版本发布和撤回时间。 |
| `behaviors` | [behavior.yaml](../examples/behavior.yaml) | 生成带有不同节点行为设置的网络文件。 |
| `catalogue` | [open-market/market.yaml](../examples/open-market/market.yaml) | 按多业务服务目录生成供给和请求。 |
| `catalogue` | [open-market/document-market.yaml](../examples/open-market/document-market.yaml) | 配置文档服务、共享组件和供应者数量。 |

复制 `explicit` 示例时，请将该目录下的三个 YAML 文件放在一起。`behaviors` 模式在输出目录中写入 `roles.json`，并为 `honest`、`endorse` 和 `report` 分别生成子目录。参数说明见[配置指南](configuration_zh.md)。
