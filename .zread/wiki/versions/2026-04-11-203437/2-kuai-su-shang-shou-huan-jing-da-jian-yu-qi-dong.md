本文档将引导您从零开始搭建通知平台的开发环境，并成功启动服务。通过本文档，您将掌握项目的基本运行流程，为深入学习和开发奠定基础。

Sources: [docs/启动.md](docs/启动.md#L1-L10), [Makefile](Makefile#L1-L74)

## 环境要求

在开始之前，请确保您的系统满足以下基本要求。通知平台基于 Go 语言开发，采用微服务架构，因此需要准备相应的运行时环境和依赖服务。

**核心环境依赖**：

| 组件 | 版本要求 | 用途 | 检查命令 |
|------|---------|------|---------|
| Go | 1.24.1+ | 运行时环境 | `go version` |
| Docker | 20.0+ | 容器化依赖服务 | `docker --version` |
| Docker Compose | 2.0+ | 编排依赖服务 | `docker-compose --version` |
| Make | 任意版本 | 构建工具 | `make --version` |

**依赖基础设施**：通知平台采用分布式架构设计，需要 MySQL、Redis、ETCD、Kafka 等基础设施支持。为简化环境搭建，项目提供了 Docker Compose 配置，可一键启动所有依赖服务。

Sources: [docs/启动.md](docs/启动.md#L24-L32), [config/config.yaml](config/config.yaml#L1-L68)

## 环境初始化流程

环境搭建遵循清晰的初始化流程，从工具链安装到依赖服务启动，每一步都经过精心设计以确保顺畅的开发体验。

```mermaid
flowchart TD
    A[检查 Go 环境] --> B[安装开发工具链]
    B --> C[启动依赖服务]
    C --> D[配置参数调整]
    D --> E[启动平台服务]
    E --> F[验证服务状态]
    
    B --> B1[golangci-lint]
    B --> B2[goimports]
    B --> B3[mockgen]
    B --> B4[wire]
    B --> B5[buf]
    
    C --> C1[MySQL:13316]
    C --> C2[Redis:6379]
    C --> C3[ETCD:12379]
    C --> C4[Kafka:9092]
    C --> C5[Prometheus:9090]
    C --> C6[Zipkin:9411]
```

### 步骤一：检查 Go 环境

通知平台使用 Go 1.24.1 或更高版本的特性，请首先确认 Go 环境已正确安装。打开终端执行版本检查命令，确保输出显示的版本号符合要求。如果版本过低或未安装，请访问 Go 官方网站下载安装包进行升级或安装。

Sources: [docs/启动.md](docs/启动.md#L18-L22)

### 步骤二：安装开发工具链

项目使用多个开发工具保障代码质量和开发效率，包括代码检查工具 golangci-lint、代码格式化工具 goimports、Mock 生成工具 mockgen、依赖注入工具 wire 和 Protobuf 工具链 buf。项目提供了自动化安装脚本，只需执行一条命令即可完成所有工具的安装配置。

```bash
make setup
```

该命令会执行 [scripts/setup.sh](scripts/setup.sh) 脚本，自动化下载并安装上述工具到您的 `$GOPATH/bin` 目录，请确保该目录已添加到系统 PATH 环境变量中。安装过程中可能需要访问外网下载资源，如遇网络问题可配置 Go 代理加速：`export GOPROXY=https://goproxy.cn,direct`。

Sources: [Makefile](Makefile#L3-L5), [docs/启动.md](docs/启动.md#L24-L32)

### 步骤三：启动依赖服务

通知平台依赖多个基础设施服务，包括数据库、缓存、消息队列、服务注册中心和可观测性组件。项目提供了 Docker Compose 配置文件 [scripts/test_docker_compose.yml](scripts/test_docker_compose.yml)，通过容器化方式统一管理这些依赖服务。

```bash
# 启动所有依赖服务
make e2e_up

# 查看服务启动状态
docker-compose -p notification-platform -f scripts/test_docker_compose.yml ps
```

执行 `make e2e_up` 后，系统将启动以下服务组件：

| 服务名称 | 端口映射 | 功能说明 |
|---------|---------|---------|
| MySQL | 13316:3306 | 关系型数据库，存储业务数据 |
| Redis | 6379:6379 | 缓存服务，提升访问性能 |
| ETCD | 12379:2379 | 服务注册与配置中心 |
| Kafka | 9092:9092, 9094:9094 | 消息队列，异步处理 |
| Prometheus | 9090:9090 | 指标采集与存储 |
| Grafana | 3000:3000 | 监控可视化面板 |
| Zipkin | 9411:9411 | 分布式链路追踪 |
| Elasticsearch | 9200:9200 | 日志存储与检索 |
| Kibana | 5601:5601 | 日志可视化界面 |

等待约 15 秒确保所有服务完成初始化，可通过 `docker ps` 命令验证容器运行状态。如果您的环境中运行了 Kubernetes，可能会出现 ETCD 端口冲突，此时可选择关闭 K8s 或修改 Docker Compose 配置中的端口映射。

Sources: [Makefile](Makefile#L28-L30), [docs/启动.md](docs/启动.md#L45-L54)

### 步骤四：配置参数调整

配置文件 [config/config.yaml](config/config.yaml) 定义了服务运行所需的各项参数，包括数据库连接、缓存配置、服务端口等关键信息。默认配置已针对本地开发环境优化，通常无需修改即可启动服务。

**核心配置项说明**：

| 配置类别 | 关键参数 | 默认值 | 说明 |
|---------|---------|--------|------|
| MySQL | dsn | localhost:13316 | 数据库连接串，包含用户名、密码、数据库名 |
| Redis | addr | localhost:6379 | Redis 服务地址 |
| ETCD | addrs | 127.0.0.1:12379 | 服务注册中心地址 |
| gRPC Server | port | 9002 | gRPC 服务监听端口 |
| Governor | port | 9003 | 治理端口（健康检查、指标） |
| Trace | endpoint | localhost:9411 | Zipkin 追踪端点 |

如需修改配置，直接编辑 `config/config.yaml` 文件即可。配置热更新机制将在后续章节详细讲解，当前阶段使用默认配置即可完成环境验证。

Sources: [config/config.yaml](config/config.yaml#L1-L68)

### 步骤五：启动平台服务

完成环境准备后，即可启动通知平台主服务。项目提供了两种启动方式以适应不同场景需求。

**方式一：一键启动（推荐初学者使用）**

```bash
make run_platform
```

该命令会自动执行以下流程：关闭已有 Docker 容器 → 重新启动依赖服务 → 等待服务初始化 → 启动平台服务。这种方式确保运行环境的干净性，适合首次启动或环境重置场景。

**方式二：仅启动平台服务**

```bash
# 前提：已执行 make e2e_up 启动依赖服务
make run_platform_only
```

该命令仅启动平台服务本身，适用于依赖服务已运行的开发调试场景，可加快启动速度。服务启动后将监听 9002 端口（gRPC）和 9003 端口（治理接口），启动成功后会显示框架初始化日志和配置加载信息。

Sources: [Makefile](Makefile#L48-L58), [docs/启动.md](docs/启动.md#L86-L103)

## 服务验证与测试

服务启动后，需要验证各组件是否正常运行。通知平台提供了多层次的验证手段，从基础健康检查到完整的可观测性监控体系。

### 健康状态检查

```bash
# 检查服务健康状态
curl http://localhost:9003/health

# 查看 Prometheus 指标
curl http://localhost:9003/metrics
```

健康检查接口返回服务的运行状态信息，包括数据库连接、缓存连接等关键组件的健康度。若返回 `{"status":"ok"}` 表示服务正常。

Sources: [docs/启动.md](docs/启动.md#L105-L114)

### 可观测性平台访问

通知平台集成了完整的可观测性体系，您可以通过以下界面监控服务运行状态：

| 平台 | 访问地址 | 用途 |
|------|---------|------|
| Prometheus | http://localhost:9090 | 指标查询与告警配置 |
| Grafana | http://localhost:3000 | 可视化监控面板（默认账号 admin/admin） |
| Zipkin | http://localhost:9411 | 分布式链路追踪查询 |
| Kibana | http://localhost:5601 | 日志检索与分析 |

Grafana 已预配置监控面板 [scripts/prometheus/grafana.json](scripts/prometheus/grafana.json)，可直观展示服务的请求量、延迟、错误率等关键指标。

Sources: [docs/启动.md](docs/启动.md#L161-L169)

### 运行测试套件

项目提供完整的测试体系，可通过 Makefile 命令执行不同类型的测试：

```bash
# 执行单元测试
make ut

# 执行集成测试（会自动启动和关闭依赖服务）
make e2e

# 执行代码规范检查
make lint
```

单元测试覆盖核心业务逻辑，集成测试验证端到端功能，代码规范检查保障代码质量。建议在开发过程中定期运行测试，确保代码变更的正确性。

Sources: [Makefile](Makefile#L15-L44)

## 常见问题排查

环境搭建过程中可能遇到各类问题，本节提供常见问题的诊断和解决方案。

**问题一：数据库连接失败**

错误现象：服务启动时报 `connection refused` 或 `access denied` 错误。排查步骤：1）检查 MySQL 容器状态：`docker ps | grep mysql`；2）验证连接参数与配置文件一致性；3）确认数据库已初始化：执行 [scripts/mysql/init.sql](scripts/mysql/init.sql) 创建数据库和表结构。

Sources: [docs/启动.md](docs/启动.md#L118-L123)

**问题二：ETCD 端口冲突**

错误现象：Docker Compose 启动时报端口 2379 已被占用。原因分析：本地运行的 Kubernetes 集群默认使用 ETCD，与 Docker Compose 配置冲突。解决方案：修改 [scripts/test_docker_compose.yml](scripts/test_docker_compose.yml) 中 ETCD 的端口映射为非冲突端口，或暂时关闭 K8s 集群。

Sources: [docs/启动.md](docs/启动.md#L55-L57)

**问题三：服务启动失败**

错误现象：服务启动后立即退出或打印异常堆栈。排查方法：1）检查日志文件：`logs/` 目录下的日志文件；2）确认依赖服务已完全启动：等待 15-20 秒后重试；3）验证端口未被占用：`lsof -i:9002` 检查端口占用情况。

Sources: [docs/启动.md](docs/启动.md#L125-L130)

## 项目结构概览

了解项目目录结构有助于快速定位代码和理解架构设计。通知平台采用标准的 Go 项目布局，清晰的分层设计保障代码的可维护性和可测试性。

```
notification-platform/
├── api/              # API 定义层：Protobuf 协议与生成代码
│   └── proto/        # Protobuf 源文件与 buf 配置
├── cmd/              # 应用入口层：可执行程序入口
│   ├── admin/        # 管理后台服务（未启用）
│   └── platform/     # 核心平台服务
├── config/           # 配置文件：服务运行参数
├── internal/         # 内部实现层：核心业务代码
│   ├── domain/       # 领域模型：业务实体定义
│   ├── service/      # 业务服务：用例编排与业务逻辑
│   ├── repository/   # 数据访问：持久化与缓存
│   ├── event/        # 事件处理：异步流程与监听器
│   └── ioc/          # 依赖注入：对象组装与生命周期
├── scripts/          # 工具脚本：环境初始化与部署
└── docs/             # 文档资源：说明文档与图片资料
```

`internal` 目录下的代码遵循领域驱动设计（DDD）原则，`domain` 定义核心业务实体，`service` 实现业务用例，`repository` 封装数据访问细节，分层架构保障了系统的高内聚低耦合特性。

Sources: [docs/启动.md](docs/启动.md#L152-L165)

## 下一步指引

恭喜您成功搭建并运行通知平台！现在您可以开始深入探索核心功能实现。建议按照以下学习路径继续阅读：

1. **理解核心流程**：阅读 [核心流程：发送一条通知](3-he-xin-liu-cheng-fa-song-tiao-tong-zhi) 了解通知发送的完整链路，从接口接收到最终投递的全过程。

2. **掌握架构设计**：学习 [架构总览：分层设计与模块职责](4-jia-gou-zong-lan-fen-ceng-she-ji-yu-mo-kuai-zhi-ze) 理解系统的整体架构和各层职责划分。

3. **深入领域模型**：研读 [领域模型：核心实体与业务抽象](5-ling-yu-mo-xing-he-xin-shi-ti-yu-ye-wu-chou-xiang) 掌握业务核心概念的抽象与建模方法。

本文档完成环境搭建使命，后续章节将带您深入技术细节，探索亿级流量通知平台的设计精髓。