通知平台采用 ELK（Elasticsearch + Logstash + Kibana）技术栈实现日志的集中化管理，为分布式系统提供统一的日志采集、存储、查询和可视化能力。该方案通过容器化部署，简化了环境配置，支持开发与测试态的快速搭建。

## 架构设计

```mermaid
graph LR
    A[应用服务<br>gRPC/HTTP] -->|JSON格式| B[日志文件<br>/logs]
    B -->|文件监控| C[Logstash<br>管道处理]
    C -->|索引写入| D[Elasticsearch<br>存储引擎]
    D -->|查询接口| E[Kibana<br>可视化界面]
    
    style A fill:#e1f5ff
    style B fill:#fff4e6
    style C fill:#f3f4f6
    style D fill:#dbeafe
    style E fill:#f0fdf4
```

ELK 日志管理系统的核心数据流采用**推拉结合**的设计模式：应用服务以结构化 JSON 格式写入本地日志文件，Logstash 通过文件输入插件实时监控日志目录，经过简单的过滤器处理后批量推送至 Elasticsearch 进行索引存储，最终通过 Kibana 提供统一的查询与可视化界面。这种架构设计避免了在应用代码中直接依赖日志收集客户端，保持了业务逻辑的纯粹性，同时通过容器卷挂载实现了日志文件的跨容器共享。

Sources: [grpc_logs.conf](scripts/logstash/pipeline/grpc_logs.conf#L1-L34), [test_docker_compose.yml](scripts/test_docker_compose.yml#L78-L121)

## 组件配置详解

### Elasticsearch 存储

Elasticsearch 作为日志存储的核心引擎，采用单节点部署模式，适用于开发测试环境。配置中禁用了 X-Pack 安全认证以简化本地开发流程，同时限制 JVM 堆内存为 512MB，在资源受限的环境下保持稳定运行。数据通过 Docker 命名卷 `esdata` 进行持久化存储，确保容器重启后日志数据不丢失。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L78-L88)

### Logstash 管道配置

Logstash 管道配置体现了**极简实用主义**原则，仅包含必要的输入、过滤和输出三个部分。输入插件配置了文件监控模式，监控 `/logs` 目录下的所有文件，从文件头部开始读取（`start_position => "beginning"`），并通过 `sincedb_path => "/dev/null"` 禁用了读取位置记录，这确保了每次 Logstash 重启时都会重新处理所有日志文件，适合开发调试场景。过滤器使用 JSON 解码器尝试解析日志消息，对于非 JSON 格式的日志通过 `skip_on_invalid_json` 参数跳过解析，保证管道处理的容错性。输出端同时配置了 Elasticsearch 索引和标准输出，前者按日期动态创建索引（`grpc-logs-YYYY.MM.dd`），后者主要用于开发阶段的即时调试。

Sources: [grpc_logs.conf](scripts/logstash/pipeline/grpc_logs.conf#L1-L34)

### 部署架构参数对比

| 组件 | 版本 | 关键配置 | 端口映射 | 适用场景 |
|------|------|----------|----------|----------|
| Elasticsearch | 8.8.0 | 单节点模式，禁用安全认证 | 9200 (HTTP), 9300 (Transport) | 开发测试环境 |
| Logstash | 8.8.0 | 禁用 X-Pack 监控 | 5001 (Beats), 9600 (监控API) | 日志管道处理 |
| Kibana | 8.8.0 | 连接本地 Elasticsearch | 5601 (Web UI) | 可视化查询 |

配置统一采用 Elastic Stack 8.8.0 版本，确保三个组件之间的 API 兼容性。Logstash 容器通过卷挂载方式同时挂载宿主机的日志目录（`../logs:/logs`）和管道配置目录（`./logstash/pipeline:/usr/share/logstash/pipeline`），实现了配置与数据的分离管理，支持在不重启容器的情况下动态调整管道配置。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L90-L105)

## 日志采集流程

```mermaid
flowchart TD
    Start[应用产生日志] --> Write[写入本地文件<br>/logs/*.log]
    Write --> Monitor[Logstash File Input<br>监控文件变化]
    Monitor --> Parse{JSON解析?}
    Parse -->|成功| Extract[提取字段]
    Parse -->|失败| Raw[保留原始消息]
    Extract --> Index[Elasticsearch<br>创建日期索引]
    Raw --> Index
    Index --> Search[Kibana 查询界面]
    
    style Start fill:#fef3c7
    style Index fill:#dbeafe
    style Search fill:#f0fdf4
```

日志采集流程遵循**文件即接口**的设计理念，应用服务只需将日志写入本地文件系统，无需集成任何日志收集客户端SDK。这种解耦设计带来三个核心优势：第一，应用代码保持纯净，不依赖特定的日志基础设施；第二，网络故障时日志仍能写入本地文件，确保数据不丢失；第三，管道处理逻辑完全由 Logstash 配置驱动，支持灵活的过滤和转换规则。当前配置采用 JSON 格式作为日志标准，应用服务应确保日志输出包含必要的结构化字段（如时间戳、日志级别、服务名称、请求ID等），以便后续在 Kibana 中构建精准的查询过滤器。

Sources: [grpc_logs.conf](scripts/logstash/pipeline/grpc_logs.conf#L9-L21)

## 部署与使用

### 环境启动

ELK 栈通过 Docker Compose 进行编排管理，与通知平台的其他基础设施组件（MySQL、Redis、Kafka、Etcd 等）共享同一配置文件。启动前需确保 Docker 环境已正确安装，且宿主机的 `logs` 目录已创建并具备写入权限。使用 `docker-compose -f scripts/test_docker_compose.yml up -d elasticsearch logstash kibana` 命令启动 ELK 三个组件，首次启动时需等待 Elasticsearch 完成初始化（约 30-60 秒），之后可通过访问 `http://localhost:5601` 进入 Kibana 界面。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L1-L121)

### Kibana 使用要点

Kibana 首次访问时会自动检测 Elasticsearch 中已存在的索引模式，通过 Stack Management > Index Patterns 创建索引模式 `grpc-logs-*`，即可在 Discover 界面中查询和过滤日志。建议在生产环境中配置 **Index Lifecycle Management (ILM)** 策略，自动清理超过保留期限的日志索引，避免存储空间无限增长。对于开发测试环境，可通过 Elasticsearch API 定期删除旧索引：`DELETE /grpc-logs-YYYY.MM.dd`。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L106-L113)

## 生产环境优化建议

当前配置针对开发测试环境进行了简化，在生产环境中需要进行以下关键优化：第一，Elasticsearch 应部署为三节点集群，启用安全认证和 TLS 加密；第二，Logstash 应配置持久化队列（`queue.type: persisted`），防止节点故障时数据丢失；第三，在应用与 Logstash 之间引入 Filebeat 作为轻量级日志采集器，通过 Beats 协议传输，减少 Logstash 直接监控文件的开销；第四，配置 Elasticsearch 的 Index Lifecycle Management（ILM）策略，设置热-温-冷分层存储和自动删除策略，平衡查询性能与存储成本。这些优化措施将 ELK 栈从开发工具提升为生产级别的日志管理平台。