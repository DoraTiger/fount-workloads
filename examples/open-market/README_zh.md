# 稀疏网络中的服务市场

[English](README.md)

这个示例把服务部署在一个连通的对等网络中，并为每个节点生成请求序列。多项服务可以依赖同一个组件，因此不同的请求也可能用到同一批供应者。

## 业务如何进入负载

目录有 11 个业务入口，24 项能力都可以直接请求。文档索引、记录核查和商品索引共用字段抽取，住宿报价和购物估价共用汇率换算，酒店和门店搜索共用地理位置查询。视频摘要需要视频卡片，卡片需要缩略图，生成缩略图又需要解码视频帧。节点也可以单独请求一次汇率换算。目录里只写每项服务的直接依赖，具体调用哪个供应者由节点在运行时决定。[业务目录](market.yaml)

阿里巴巴的生产追踪记录显示，一笔请求可以触发一条微服务调用链。DeathStarBench 的酒店搜索会调用地理检索和房价服务，Google Online Boutique 为商品浏览和结账设置了不同的请求权重。示例参考这些做法设计服务依赖和请求分布。节点之间联系的疏密、会话长度、请求比例、服务质量和发布频率由 YAML 指定。[阿里巴巴生产追踪数据](https://github.com/alibaba/clusterdata/tree/master/cluster-trace-microservices-v2021) · [SoCC 论文](https://cds-macau.github.io/publication/conference-paper/characterizing-microservice-dependency-and-performance-alibaba-trace-analysis/) · [酒店搜索实现](https://github.com/delimitrou/DeathStarBench/blob/master/hotelReservation/services/search/server.go) · [Online Boutique 请求负载](https://github.com/GoogleCloudPlatform/microservices-demo/blob/main/src/loadgenerator/locustfile.py)

## 配置字段

- `topology` 设置连通图的边数和连接分布。`services` 列出每项能力的供应者数量和直接依赖。采用 `placement: fixed` 时，生成器按指定数量分配供应者，并为复合能力的供应者保留能提供所需组件的邻居。
- `demand` 设置每个节点的兴趣数量、会话时长和请求分布。每笔请求的目标可以是当前业务入口、依赖路径上的组件或独立的叶子能力。
- `quality` 设置质量分布。`versions` 控制版本发布间隔、重叠时间和前驱声明概率。将 `mean_interval_seconds` 设为 0 可关闭换版。
- `malicious` 设置节点行为。`share_bp` 以基点指定节点比例，生成器将节点总数乘以该比例后向下取整。入选节点的设置写入 `network.json` 的 `behaviors`。

本目录的配置中，每项能力至多依赖一项其他能力，输出格式为 `peer-events.v1`。如需为一项能力设置多个直接依赖，可使用 [`graph` 模式](../../docs/workload-model_zh.md)，含分叉依赖的负载使用 `peer-events.v2`。

## 生成节点输入

在仓库根目录执行以下命令。

```sh
python generate_workload.py examples/open-market/market.yaml output/open-market/world
python generate_transaction.py output/open-market/world
```

每个节点的 `node.json` 和 `events.jsonl` 位于 `output/open-market/world/transactions/` 下对应的节点目录中。详见[配置指南](../../docs/configuration_zh.md)。
