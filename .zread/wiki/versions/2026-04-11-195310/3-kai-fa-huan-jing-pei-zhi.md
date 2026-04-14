本文档详细说明通知平台项目的开发环境搭建步骤、必需工具链、配置参数以及日常开发流程。通过本文档，开发者可以快速配置完整的开发环境，并理解项目的各个配置项如何影响系统行为。

## 环境前提条件

通知平台采用 Go 1.24.1 作为开发语言版本，并依赖一系列基础设施服务形成完整的开发测试环境。在开始配置前，请确保您的系统已安装 Docker 和 Docker Compose，这是启动本地基础设施服务的核心依赖。

### 核心依赖版本要求

| 组件类型 | 组件名称 | 版本要求 | 用途说明 |
|---------|---------|---------|---------|
| 编程语言 | Go | 1.24.1+ | 核心开发语言运行时 |
| 容器运行时 | Docker | 最新稳定版 | 运行基础设施服务 |
| 容器编排 | Docker Compose | 最新稳定版 | 管理多容器应用 |

Sources: [go.mod](go.mod#L1-L5)

## 开发工具链安装

项目提供了自动化安装脚本，通过 Makefile 的 setup 命令一键安装所有必需的开发工具。该脚本会安装代码格式化工具、代码生成器、依赖注入框架以及 gRPC 工具链。执行安装后，工具会被安装到 `$GOPATH/bin` 目录，请确保该目录已添加到系统 PATH 环境变量中。

```bash
make setup
```

安装脚本会完成以下配置：复制 Git hooks 到 `.git/hooks` 目录以启用代码提交前的自动检查，安装 `golangci-lint v1.64.8` 用于代码质量审查，安装 `goimports` 优化 import 语句，安装 `mockgen` 生成测试替身，安装 `wire` 管理依赖注入代码生成，以及安装 `buf v1.50.1` 作为 Protocol Buffers 工具链。

Sources: [scripts/setup.sh](scripts/setup.sh#L1-L33)

### 开发工具清单

| 工具名称 | 安装版本 | 功能说明 |
|---------|---------|---------|
| golangci-lint | v1.64.8 | 静态代码分析、代码规范检查 |
| goimports | latest | 自动管理 import 语句、代码格式化 |
| mockgen | latest | 生成 Mock 对象，用于单元测试 |
| wire | latest | 依赖注入代码生成器 |
| buf | v1.50.1 | Protocol Buffers 编译、格式化、lint |

Sources: [scripts/setup.sh](scripts/setup.sh#L21-L32)

## 基础设施服务配置

项目通过 Docker Compose 编排了一套完整的本地开发环境，涵盖数据存储、消息队列、服务发现、可观测性等核心组件。所有服务配置定义在 `scripts/test_docker_compose.yml` 文件中，可通过 Makefile 命令快速启动或停止。

### 本地服务架构图

```mermaid
graph TB
    subgraph "应用层"
        APP[Notification Platform<br/>:9002 gRPC]
        GOV[Governor<br/>:9003]
    end
    
    subgraph "数据存储层"
        MySQL[(MySQL 8.0.29<br/>:13316)]
        Redis[(Redis + Bloom<br/>:6379)]
    end
    
    subgraph "服务协调层"
        Etcd[(etcd v3.5.9<br/>:12379)]
        Kafka[Apache Kafka 3.7.0<br/>:9092/:9094]
    end
    
    subgraph "可观测性层"
        Prom[Prometheus<br/>:9090]
        Grafana[Grafana<br/>:3000]
        Zipkin[Zipkin<br/>:9411]
    end
    
    subgraph "日志系统"
        ES[Elasticsearch<br/>:9200]
        Logstash[Logstash<br/>:5001]
        Kibana[Kibana<br/>:5601]
    end
    
    APP --> MySQL
    APP --> Redis
    APP --> Etcd
    APP --> Kafka
    APP --> Prom
    APP --> Zipkin
    APP --> ES
    
    Prom --> Grafana
    Logstash --> ES
    ES --> Kibana
```

Sources: [scripts/test_docker_compose.yml](scripts/test_docker_compose.yml#L1-L121)

### 服务端口映射表

| 服务名称 | 容器端口 | 主机端口 | 关键配置说明 |
|---------|---------|---------|------------|
| MySQL | 3306 | 13316 | 启用 mysql_native_password 认证，自动执行 init.sql |
| Redis | 6379 | 6379 | 加载 RedisBloom 模块，启用 keyspace 通知 |
| Kafka | 9092/9094 | 9092/9094 | KRaft 模式（无 Zookeeper），自动创建 Topic |
| etcd | 2379/2380 | 12379/12380 | 单节点集群模式 |
| Prometheus | 9090 | 9090 | 启用 remote write 接收器 |
| Grafana | 3000 | 3000 | 企业版镜像 |
| Zipkin | 9411 | 9411 | Slim 版本镜像 |
| Elasticsearch | 9200/9300 | 9200/9300 | 单节点模式，禁用安全认证 |
| Logstash | 5000/9600 | 5001/9600 | 挂载本地 logs 目录 |
| Kibana | 5601 | 5601 | 连接本地 Elasticsearch |

Sources: [scripts/test_docker_compose.yml](scripts/test_docker_compose.yml#L2-L121)

### 启动与停止命令

使用以下 Makefile 命令管理本地开发环境。建议在首次运行或执行集成测试前，先清理旧环境再重新启动，以确保环境的干净状态。

| 命令 | 功能说明 | 适用场景 |
|------|---------|---------|
| `make e2e_up` | 启动所有基础设施服务 | 首次搭建环境、手动测试 |
| `make e2e_down` | 停止并删除所有容器和卷 | 清理环境、重置数据 |
| `make e2e` | 自动化集成测试流程 | CI/CD 流水线、完整测试 |
| `make run_platform` | 启动平台应用（含环境启动） | 快速启动完整开发环境 |
| `make run_platform_only` | 仅启动平台应用 | 基础设施已就绪时 |

Sources: [Makefile](Makefile#L43-L74)

## 应用配置详解

应用配置文件 `config/config.yaml` 定义了系统的核心运行参数，涵盖数据库连接、缓存策略、服务端口、分布式追踪等关键配置项。理解这些配置有助于在不同环境下正确调整系统行为。

### 数据存储配置

MySQL 配置使用 DSN 连接字符串，指定了字符集为 utf8mb4、时区为本地时区，并开启了预处理语句参数插值以提升性能。Redis 配置相对简单，仅需地址参数，应用层会根据功能需求选择不同的数据结构。etcd 配置用于服务注册与发现、分布式锁等协调功能，connectTimeout 设置为 1 秒以快速发现连接问题。

```yaml
mysql:
  dsn: "root:root@tcp(localhost:13316)/notification?charset=utf8mb4&collation=utf8mb4_general_ci&parseTime=True&loc=Local&timeout=1s&readTimeout=3s&writeTimeout=3s&multiStatements=true&interpolateParams=true"

redis:
  addr: "localhost:6379"

etcd:
  addrs:
    - "127.0.0.1:12379"
  connectTimeout: "1s"
  secure: false
```

Sources: [config/config.yaml](config/config.yaml#L1-L9)

### 服务端口配置

平台应用通过 Governor 提供 HTTP 健康检查和 Prometheus 指标暴露端口，gRPC 服务则是主要的业务入口。两个端口均绑定在 `0.0.0.0` 以允许容器内外访问，生产环境建议结合防火墙规则进行访问控制。

| 服务类型 | 默认端口 | 功能说明 |
|---------|---------|---------|
| Governor | 9003 | 健康检查、Prometheus 指标暴露 |
| gRPC | 9002 | 业务 API 服务入口 |

Sources: [config/config.yaml](config/config.yaml#L11-L16)

### 高级特性配置

分片调度器配置控制着分布式环境下的任务分片与调度策略，包括批量大小自适应调整、错误事件检测与熔断、并发控制等机制。这些参数影响系统在高并发场景下的吞吐量与稳定性，生产环境需要根据实际负载进行调整。

```yaml
sharding_scheduler:
  maxLockedTablesKey: "maxLockedTablesKey"
  maxLockedTables: 10
  minLoopDuration: 1000000000
  batchSize: 100
  batchSizeAdjuster:
    initBatchSize: 100
    minBatchSize: 50
    maxBatchSize: 200
    adjustStep: 5
    cooldownPeriod: 5000000000
```

Sources: [config/config.yaml](config/config.yaml#L45-L67)

### 分布式追踪配置

系统采用 Zipkin 作为分布式追踪后端，通过 OpenTelemetry SDK 采集和上报链路数据。serviceName 配置项定义了服务在追踪系统中的标识名称，建议使用有意义的服务名以便在复杂调用链中快速定位问题。

```yaml
trace:
  zipkin:
    endpoint: "http://localhost:9411/api/v2/spans"
    serviceName: "notification-platform"
```

Sources: [config/config.yaml](config/config.yaml#L30-L33)

## 代码质量保障流程

项目通过 Git Hooks 实现了自动化的代码质量检查流程，在代码提交和推送时自动执行格式化、静态检查和测试。这套机制确保所有进入代码库的代码都符合团队规范，降低代码审查成本。

### Git Hooks 执行流程

```mermaid
flowchart TD
    A[git commit] --> B[Pre-Commit Hook]
    B --> C{执行 make check}
    C -->|成功| D[允许提交]
    C -->|失败| E[终止提交<br/>提示文件变更]
    
    F[git push] --> G[Pre-Push Hook]
    G --> H{执行 make lint}
    H -->|成功| I{执行 make e2e}
    I -->|成功| J[允许推送]
    H -->|失败| K[终止推送<br/>提示规范问题]
    I -->|失败| L[终止推送<br/>提示测试失败]
    
    style D fill:#90EE90
    style J fill:#90EE90
    style E fill:#FFB6C1
    style K fill:#FFB6C1
    style L fill:#FFB6C1
```

Sources: [scripts/git/pre-commit](scripts/git/pre-commit#L1-L9), [scripts/git/pre-push](scripts/git/pre-push#L1-L24)

### Pre-Commit 检查机制

Pre-Commit Hook 在每次 `git commit` 时触发，执行 `make check` 命令。该命令依次运行 `make fmt` 格式化代码和 `make tidy` 整理依赖。如果检测到文件发生变更，说明存在未符合规范的代码格式或依赖配置，此时会终止提交并要求开发者将变更添加到本次提交中。

Sources: [scripts/git/pre-commit](scripts/git/pre-commit#L1-L9)

### Pre-Push 检查机制

Pre-Push Hook 在每次 `git push` 时触发，执行更严格的检查流程。首先运行 `make lint` 进行代码规范检查，静态分析代码质量、潜在 bug 和编码风格问题。检查通过后继续执行 `make e2e`，启动完整的集成测试环境并运行测试用例。只有两个检查全部通过，代码才能推送到远程仓库。

Sources: [scripts/git/pre-push](scripts/git/pre-push#L1-L24)

## 日常开发工作流

了解日常开发中使用的主要 Makefile 命令，可以显著提升开发效率。下图展示了典型开发场景下的命令使用流程，从环境搭建到代码质量验证的完整闭环。

### 开发流程示意图

```mermaid
flowchart LR
    A[首次搭建] -->|make setup| B[安装工具链]
    B --> C[编写代码]
    C --> D[make check<br/>格式化&整理依赖]
    D --> E[make ut<br/>单元测试]
    E --> F[make run_platform<br/>本地验证]
    F --> G[make lint<br/>规范检查]
    G --> H[git commit<br/>触发 pre-commit]
    H --> I[git push<br/>触发 pre-push]
    
    style A fill:#E6E6FA
    style F fill:#FFFACD
    style I fill:#E0FFFF
```

Sources: [Makefile](Makefile#L1-L74)

### 常用开发命令速查

| 命令 | 执行时机 | 主要功能 | 注意事项 |
|------|---------|---------|---------|
| `make setup` | 首次克隆项目后 | 安装所有开发工具、配置 Git Hooks | 需确保 `$GOPATH/bin` 在 PATH 中 |
| `make check` | 提交代码前 | 格式化代码、整理依赖 | 会修改文件，需重新 add |
| `make ut` | 编写单元测试后 | 执行单元测试（race 检测） | 仅运行 unit tag 测试 |
| `make lint` | 推送代码前 | 静态代码分析 | 遵循 `.golangci.yaml` 规则 |
| `make grpc` | 修改 Proto 文件后 | 格式化、lint 和生成 gRPC 代码 | 依赖 buf 工具 |
| `make gen` | 添加 wire 或 mock 时 | 运行代码生成器 | 需在代码中添加 `go:generate` 指令 |

Sources: [Makefile](Makefile#L1-L74)

## 环境验证清单

完成环境配置后，建议按照以下清单逐项验证，确保开发环境配置正确无误。

### 验证步骤

| 步骤 | 验证命令 | 预期结果 | 故障排查 |
|-----|---------|---------|---------|
| 1. 工具链完整性 | `which golangci-lint wire mockgen buf` | 输出所有工具路径 | 检查 `$GOPATH/bin` 是否在 PATH 中 |
| 2. 基础设施启动 | `make e2e_up && docker ps` | 看到 10 个运行中的容器 | 检查 Docker 服务是否运行 |
| 3. 数据库初始化 | `mysql -h 127.0.0.1 -P 13316 -u root -proot -e "show databases;"` | 输出包含 notification 数据库 | 检查 init.sql 是否执行成功 |
| 4. 运行单元测试 | `make ut` | 所有测试通过 | 检查测试代码与依赖版本 |
| 5. 运行集成测试 | `make e2e` | 所有测试通过 | 检查容器网络与端口冲突 |
| 6. 启动应用 | `make run_platform_only` | 应用正常启动且无错误日志 | 检查 config.yaml 配置项 |

Sources: [Makefile](Makefile#L1-L74), [scripts/test_docker_compose.yml](scripts/test_docker_compose.yml#L1-L121)

## 下一步学习

环境配置完成后，建议继续阅读以下文档以深入理解项目架构：

- **[项目目录结构](4-xiang-mu-mu-lu-jie-gou)**：了解代码组织方式和模块划分原则
- **[领域驱动设计架构](5-ling-yu-qu-dong-she-ji-jia-gou)**：理解项目的分层架构和领域模型设计
- **[快速启动](2-kuai-su-qi-dong)**：快速验证环境配置并运行第一个示例