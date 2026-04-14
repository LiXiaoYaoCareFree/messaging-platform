通知平台是一个面向高并发场景设计的统一消息发送系统，旨在为业务方提供可靠、灵活、可扩展的通知服务。平台采用 Go 语言开发，基于 gRPC 构建服务接口，整合了 MySQL、Redis、Kafka、ETCD 等核心技术组件，形成了从请求接入、消息处理到渠道发送的完整链路。系统通过分库分表、缓存策略、异步消息队列等技术手段，支撑亿级流量下的稳定运行，并为每一条通知提供可靠性保障和全链路可观测性。

Sources: [启动.md](docs/启动.md#L1-L15), [config.yaml](config/config.yaml#L1-L68)

## 核心架构概览

平台采用分层架构设计，从上至下分为接入层、业务层、领域层和基础设施层。接入层通过 gRPC 和 HTTP 接口对外提供服务，业务层处理配置、配额、模板、调度等核心逻辑，领域层封装通知、渠道、服务商等核心实体，基础设施层则负责数据库访问、缓存、消息队列等技术实现。这种分层设计使各层职责清晰，便于独立演进和测试。

```mermaid
graph TB
    subgraph "接入层 (API Layer)"
        A1[gRPC Server<br/>:9002]
        A2[HTTP Server]
        A3[Governor<br/>:9003]
    end
    
    subgraph "业务层 (Service Layer)"
        B1[Notification Service]
        B2[Template Service]
        B3[Quota Service]
        B4[Scheduler Service]
        B5[Config Service]
    end
    
    subgraph "领域层 (Domain Layer)"
        C1[Notification<br/>通知实体]
        C2[Template<br/>模板实体]
        C3[Provider<br/>服务商实体]
        C4[Channel<br/>渠道实体]
        C5[TxNotification<br/>事务消息]
    end
    
    subgraph "基础设施层 (Infrastructure Layer)"
        D1[Repository<br/>数据访问]
        D2[Cache<br/>多级缓存]
        D3[MQ<br/>消息队列]
        D4[Registry<br/>服务注册]
    end
    
    subgraph "外部依赖 (External Dependencies)"
        E1[(MySQL<br/>分库分表)]
        E2[(Redis<br/>缓存/限流)]
        E3[Kafka<br/>异步队列]
        E4[ETCD<br/>服务发现]
        E5[Prometheus<br/>监控]
        E6[Zipkin<br/>链路追踪]
    end
    
    A1 --> B1
    A2 --> B1
    A3 -.-> A1
    
    B1 --> C1
    B1 --> C4
    B2 --> C2
    B3 --> C1
    B4 --> C1
    B5 --> C3
    
    C1 --> D1
    C1 --> D3
    C2 --> D2
    C3 --> D4
    
    D1 --> E1
    D2 --> E2
    D3 --> E3
    D4 --> E4
    
    A1 -.-> E5
    A1 -.-> E6
```

Sources: [启动.md](docs/启动.md#L132-L150), [main.go](cmd/platform/main.go#L1-L50)

## 核心特性矩阵

平台针对亿级流量场景设计了多维度技术特性，从可靠性、性能、可观测性等方面提供全面支持。以下表格展示了核心特性及其对应的技术实现：

| 特性维度 | 核心特性 | 技术实现 | 业务价值 |
|---------|---------|---------|---------|
| **可靠性保障** | 事务消息 | 预发送-确认机制，状态回查 | 确保业务操作与通知发送的一致性 |
| | 故障转移 | 渠道降级，服务商切换 | 单点故障不影响整体可用性 |
| | 幂等发送 | 基于唯一键的请求去重 | 防止重复发送，保证消息语义 |
| **性能优化** | 分库分表 | 哈希路由算法，动态扩容 | 支撑海量数据存储与查询 |
| | 多级缓存 | 本地缓存 + Redis 缓存 | 降低数据库压力，提升响应速度 |
| | 批量发送 | 动态批次调整，资源控制 | 提升吞吐量，降低接口调用次数 |
| | 异步处理 | Kafka 消息队列削峰填谷 | 应对流量洪峰，平滑处理请求 |
| **资源控制** | 配额管理 | 容量规划，月度重置 | 防止资源滥用，控制成本 |
| | 限流熔断 | 令牌桶限流，熔断降级 | 高并发下的自我保护 |
| **可观测性** | 全链路追踪 | Zipkin 分布式追踪 | 快速定位性能瓶颈和故障点 |
| | 指标监控 | Prometheus + Grafana | 实时掌握系统运行状态 |
| | 日志聚合 | ELK Stack 日志分析 | 便于问题排查和审计追溯 |

Sources: [启动.md](docs/启动.md#L72-L98), [config.yaml](config/config.yaml#L29-L68)

## 项目目录结构

项目采用标准 Go 项目布局，清晰的目录划分体现了分层架构的设计理念。`cmd` 目录存放可执行程序入口，`internal` 目录包含所有业务实现代码，`api` 目录定义接口协议，`config` 目录管理配置文件。`internal` 下进一步按照架构层次组织代码，`domain` 定义核心实体，`service` 实现业务逻辑，`repository` 封装数据访问，`pkg` 提供通用工具库。

```
notification-platform/
├── api/                    # API 定义与协议文件
│   └── proto/              # Protobuf 定义
│       ├── notification/   # 通知服务接口定义
│       ├── config/         # 配置服务接口定义
│       └── gen/            # 生成的代码
├── cmd/                    # 可执行程序入口
│   ├── platform/           # 平台服务主入口
│   │   ├── ioc/           # 依赖注入配置
│   │   └── main.go        # 启动入口
│   └── admin/             # 管理服务入口（未启用）
├── internal/               # 内部业务代码
│   ├── domain/            # 领域模型层
│   │   ├── notification.go    # 通知实体
│   │   ├── template.go        # 模板实体
│   │   ├── provider.go        # 服务商实体
│   │   ├── tx_notification.go # 事务消息实体
│   │   └── quota.go           # 配额实体
│   ├── service/           # 业务服务层
│   │   ├── notification/  # 通知服务
│   │   ├── scheduler/     # 调度服务
│   │   ├── sender/        # 发送服务
│   │   ├── channel/       # 渠道管理
│   │   └── template/      # 模板服务
│   ├── repository/        # 数据访问层
│   │   ├── dao/          # 数据访问对象
│   │   ├── cache/        # 缓存访问
│   │   └── notification.go
│   ├── event/            # 事件处理
│   │   ├── notification/ # 通知事件
│   │   ├── failover/     # 故障转移事件
│   │   └── ratelimit/    # 限流事件
│   ├── pkg/              # 通用工具包
│   │   ├── ratelimit/    # 限流实现
│   │   ├── sharding/     # 分库分表
│   │   ├── retry/        # 重试机制
│   │   └── idempotent/   # 幂等控制
│   └── ioc/              # 依赖注入容器
│       ├── db.go         # 数据库初始化
│       ├── redis.go      # Redis 初始化
│       ├── grpc.go       # gRPC 初始化
│       └── provider.go   # 服务商初始化
├── config/               # 配置文件
│   └── config.yaml       # 主配置文件
├── scripts/              # 辅助脚本
│   ├── mysql/            # 数据库初始化脚本
│   ├── prometheus/       # 监控配置
│   └── logstash/         # 日志管道配置
└── docs/                 # 项目文档
    └── 启动.md           # 启动指南
```

Sources: [启动.md](docs/启动.md#L132-L150)

## 技术栈全景图

平台整合了现代化微服务架构所需的核心技术组件，构建了从服务通信、数据存储、服务治理到监控运维的完整技术体系。以下表格呈现了各层次的技术选型：

| 层次 | 技术组件 | 版本要求 | 核心作用 |
|-----|---------|---------|---------|
| **开发框架** | Go | 1.24.1+ | 主开发语言，提供高并发支持 |
| | EGO Framework | - | 微服务框架，集成配置、日志、追踪 |
| **服务通信** | gRPC | - | 高性能 RPC 框架，Protobuf 序列化 |
| | HTTP | - | RESTful API 支持，健康检查 |
| **数据存储** | MySQL | - | 关系型数据库，分库分表存储业务数据 |
| | Redis | - | 缓存、限流、分布式锁 |
| **消息队列** | Kafka | - | 异步消息处理，削峰填谷 |
| **服务治理** | ETCD | - | 服务注册发现、分布式配置 |
| **监控追踪** | Prometheus | - | 指标采集与告警 |
| | Grafana | - | 可视化监控面板 |
| | Zipkin | - | 分布式链路追踪 |
| **日志系统** | ELK Stack | - | Elasticsearch + Logstash + Kibana 日志聚合分析 |
| **代码质量** | golangci-lint | - | 代码规范检查 |
| | Wire | - | 依赖注入代码生成 |
| | Mockgen | - | Mock 代码生成 |
| | Buf | - | Protobuf 工具链 |

Sources: [启动.md](docs/启动.md#L17-L43), [启动.md](docs/启动.md#L157-L176)

## 核心服务与端口

平台启动后提供多个服务端点，每个服务承担不同的职责。Governator 服务提供健康检查、指标暴露等治理能力，gRPC 服务承载业务请求，外部依赖服务各自监听独立端口。以下端口映射表帮助理解服务间的通信关系：

| 服务名称 | 端口 | 协议 | 服务说明 |
|---------|------|------|---------|
| **platform gRPC** | 9002 | gRPC | 平台核心业务服务端口 |
| **governor** | 9003 | HTTP | 治理服务端口，提供健康检查和 Prometheus 指标 |
| **MySQL** | 13316 | TCP | 数据库服务端口（分库分表数据存储） |
| **Redis** | 6379 | TCP | 缓存服务和分布式锁 |
| **Kafka** | 9092/9094 | TCP | 消息队列服务端口 |
| **ETCD** | 12379 | gRPC | 服务注册中心和配置中心 |
| **Prometheus** | 9090 | HTTP | 监控指标采集与查询服务 |
| **Grafana** | 3000 | HTTP | 监控数据可视化面板 |
| **Zipkin** | 9411 | HTTP | 分布式链路追踪查询服务 |
| **Kibana** | 5601 | HTTP | 日志查询与分析界面 |

Sources: [启动.md](docs/启动.md#L157-L176), [config.yaml](config/config.yaml#L8-L16)

## 学习路径指引

作为概览文档，本文旨在帮助您建立对亿级流量通知平台的整体认知。平台的技术方案涵盖微服务架构、领域驱动设计、高并发优化、可靠性保障等多个技术维度，每个维度都有独立的章节深入讲解。建议您按照以下路径循序渐进地探索：

**第一步：快速上手** — 如果您希望尽快在本地运行起通知平台，请阅读 [快速上手：环境搭建与启动](2-kuai-su-shang-shou-huan-jing-da-jian-yu-qi-dong)，其中提供了详细的环境准备、依赖安装、服务启动和验证步骤。

**第二步：理解核心流程** — 掌握平台如何处理一条通知请求，从接收、验证、路由、发送到回调的完整链路，请阅读 [核心流程：发送一条通知](3-he-xin-liu-cheng-fa-song-tiao-tong-zhi)。

**第三步：深入架构设计** — 要理解平台的设计思想和模块职责划分，建议阅读 [架构总览：分层设计与模块职责](4-jia-gou-zong-lan-fen-ceng-she-ji-yu-mo-kuai-zhi-ze)，其中详细讲解了分层架构的优势和各层职责。

**第四步：探索核心技术** — 根据您的兴趣和需求，选择性深入以下技术专题：
- **可靠性保障**：[事务消息：预发送与确认机制](8-shi-wu-xiao-xi-yu-fa-song-yu-que-ren-ji-zhi) 和 [故障转移：容错机制与降级方案](17-gu-zhang-zhuan-yi-rong-cuo-ji-zhi-yu-jiang-ji-fang-an)
- **性能优化**：[分库分表：数据分片与路由算法](19-fen-ku-fen-biao-shu-ju-fen-pian-yu-lu-you-suan-fa) 和 [异步处理：消息队列与削峰填谷](20-yi-bu-chu-li-xiao-xi-dui-lie-yu-xue-feng-tian-gu)
- **可观测性**：[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi) 和 [性能追踪：分布式链路与日志分析](24-xing-neng-zhui-zong-fen-bu-shi-lian-lu-yu-ri-zhi-fen-xi)