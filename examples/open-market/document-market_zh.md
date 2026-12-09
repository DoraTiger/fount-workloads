# 文档索引与字段抽取的合成市场

[English](document-market.md)

[文档服务目录](document-market.yaml)用 `requires` 指定每项服务的直接依赖。例如，`document_index` 和 `field_completeness` 都依赖 `field_extract`。`providers` 指定供应者数量，`contract` 标识输出格式相同的能力。

## 业务依据与组合

| 业务 | 怎样使用下游结果 | 参考资料 |
|---|---|---|
| 索引与字段核查 | 数字单据索引、字段完整性核查和发票登记分别请求同一字段抽取能力。扫描件需要 OCR，可填写的 PDF 可以直接读取表单字段。示例允许三类抽取器共用部分供应者，约定返回同一组规范化的发票字段。 | OpenSearch 摄取附件可调用 Tika 提取内容。DocILE 定义了商业单据的字段定位与抽取任务。PDFBox 提供具名表单字段的读取接口。[OpenSearch](https://docs.opensearch.org/latest/install-and-configure/additional-plugins/ingest-attachment-plugin/) · [DocILE](https://docile.rossum.ai/) · [PDFBox 表单](https://pdfbox.apache.org/docs/2.0.13/javadocs/org/apache/pdfbox/pdmodel/interactive/form/PDAcroForm.html) |
| 明细导出与表格检索 | 发票金额核查和明细导出都需要发票行项目。采购单行项目与发票行项目约定返回共同字段，如项目、数量和单价。两类解析都依赖单元格结构，同一份单元格数据也可以用来建立表格索引。 | DocILE 区分关键字段与行项目识别。PubTables-1M 分别标注表格区域、行列与单元格。在示例中，结构识别读取表格检测找到的区域。[DocILE](https://docile.rossum.ai/) · [PubTables-1M](https://github.com/microsoft/table-transformer) |
| 学术文档检索 | 引文索引与书目导出复用参考文献解析。文献列表提取与文首解析共享带位置信息的文本。另一种元数据目录可以直接读取文件内嵌的标题和作者。 | GROBID 的级联解析、文首及参考文献接口给出了分阶段处理的实例，PDFBox 可读取文档自身的元数据。[GROBID 架构](https://grobid.readthedocs.io/en/latest/Principles/) · [GROBID API](https://grobid.readthedocs.io/en/latest/Grobid-service/) · [PDF 元数据](https://pdfbox.apache.org/docs/2.0.13/javadocs/org/apache/pdfbox/pdmodel/PDDocumentInformation.html) |

目录有 18 个顶层入口、33 种可独立请求的能力，11 种组件被至少两种上层能力直接复用。最长的一条链是“发票明细导出 → 发票行项目 → 表格单元格 → 表格区域 → 页面图像”。这个目录中的每项能力至多有一个直接下游。

## 控制需求与质量

- 每个节点从业务入口中抽取 1–3 项作为自己的兴趣。数字单据索引的入选权重为 4，字段完整性核查和扫描件索引各为 2，其余入口为 1。选好兴趣后，每笔请求有 65% 的概率发给当前入口，25% 的概率直接请求它的一个下游组件，10% 的概率请求该节点的一项独立叶子能力。
- `quality.mean_bp` 和 `quality.scale_bp` 设置质量均值和波动尺度，单位为基点。`loading` 控制供应者共享质量因子的权重。也可在展开后的 `publish` 事件中用 `quality_bp` 指定单个版本的质量。
- `versions.mean_interval_seconds` 设置每个供应者发布新版的平均间隔。`declared_share` 是新版声明前驱的概率。

## 生成节点输入

在仓库根目录执行以下命令。

```sh
python generate_workload.py examples/open-market/document-market.yaml output/documents/world
python generate_transaction.py output/documents/world
```

`tps` 表示每个节点每秒发起的根请求数。用 `--set` 覆盖单个参数，例如 `--set seconds=10`。调整 `nodes` 时，生成器会按比例缩放边数和各项能力的供应者数量。详见[文档市场参数](../../docs/configuration_zh.md#文档市场参数)。
