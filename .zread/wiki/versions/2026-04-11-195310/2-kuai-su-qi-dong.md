快速启动指南将帮助您在最短时间内运行通知平台。通知平台是一个基于Go语言和gRPC构建的高可用消息分发系统，支持多渠道通知发送、配额控制、容灾切换等企业级特性。本文档将引导您完成环境准备、服务启动和基础验证三个核心阶段，确保您能够快速体验平台的完整功能。

## 环境要求与工具安装

通知平台对开发环境有明确的版本要求，您需要确保本地已安装Go 1.24.1或更高版本的编译环境，以及Docker和Docker Compose用于启动依赖服务。项目通过自动化脚本简化了开发工具链的安装过程，包括代码规范检查工具golangci-lint、依赖注入工具wire、Mock生成工具mockgen以及Protobuf工具链buf。执行`make setup`命令即可完成所有工具的自动安装，该脚本会检测您的操作系统并采用合适的包管理器进行部署。

Sources: [docs/启动.md](docs/启动.md#L18-L36)

## 依赖服务启动流程

通知平台采用微服务架构，依赖MySQL、Redis、Kafka、ETCD等多个基础设施组件。为了简化环境搭建，项目提供了完整的Docker Compose配置文件，通过单条命令即可启动全部依赖服务。整个启动流程遵循"清理旧环境→启动新环境→等待就绪"的顺序，确保每次启动都是干净、可预测的状态。下图展示了从执行命令到服务就绪的完整流程：

```mermaid
flowchart TD
    A[执行 make e2e_up] --> B[Docker Compose 启动容器组]
    B --> C{等待服务就绪<br/>约15秒}
    C --> D[MySQL 数据库<br/>端口: 13316]
    C --> E[Redis 缓存<br/>端口: 6379]
    C --> F[Kafka 消息队列<br/>端口: 9092/9094]
    C --> G[ETCD 配置中心<br/>端口: 2379]
    C --> H[监控系统<br/>Prometheus: 9090<br/>Grafana: 3000]
    C --> I[Zipkin 追踪<br/>端口: 9411]
    C --> J[ELK 日志栈<br/>Kibana: 5601]
    D & E & F & G & H & I & J --> K[所有服务就绪<br/>可以启动平台]
```

执行环境启动命令时，需要注意端口冲突问题。如果您的本地环境已运行Kubernetes或ETCD服务，可能会遇到2379端口占用。解决方案有两种：临时关闭K8s集群，或修改`scripts/test_docker_compose.yml`中ETCD的端口映射配置。启动成功后，您将看到类似下图的容器状态输出：

Sources: [Makefile](Makefile#L34-L36)

## 平台服务启动方式

平台服务提供了两种启动模式以适应不同场景。第一种模式是完整启动流程，通过`make run_platform`命令自动完成环境清理、依赖启动和服务运行的全流程，适合首次运行或需要洁净环境的场景。该命令会先执行`make e2e_down`清理旧容器，再执行`make e2e_up`启动新容器，等待15秒确保所有依赖服务就绪后，最后启动平台主进程。第二种模式是独立启动流程，适用于已启动依赖服务的情况下，直接执行`make run_platform_only`命令，该模式不会重复启动Docker容器，适合开发调试过程中的快速重启。

Sources: [Makefile](Makefile#L62-L71)

## 配置文件解析

项目的核心配置文件位于`config/config.yaml`，采用YAML格式声明式配置各个组件。以下是主要配置项的详细说明：

| 配置项 | 默认值 | 说明 |
|-------|--------|------|
| mysql.dsn | localhost:13316 | MySQL连接字符串，包含主机、端口、用户名、超时等参数 |
| redis.addr | localhost:6379 | Redis服务地址，用于缓存和分布式锁 |
| etcd.addrs | 127.0.0.1:12379 | ETCD集群地址，用于服务注册与配置中心 |
| server.grpc.port | 9002 | gRPC服务监听端口 |
| server.governor.port | 9003 | 治理端口，提供健康检查和监控指标 |
| trace.zipkin.endpoint | localhost:9411 | Zipkin分布式追踪服务地址 |
| pool.coreGo | 1500 | goroutine池核心数量，控制并发处理能力 |

配置文件中的关键参数包括：数据库连接池参数（timeout、readTimeout、writeTimeout）控制数据库操作的超时行为；goroutine池配置（initGo、coreGo、maxGo）决定平台的并发处理能力；分片调度器配置（batchSize、maxLockedTables）影响批量任务处理的性能。您可以根据实际硬件资源和业务负载调整这些参数。

Sources: [config/config.yaml](config/config.yaml#L1-L68)

## 服务验证与监控访问

平台启动成功后，将默认监听9002端口的gRPC服务和9003端口的治理服务。您可以通过以下方式验证服务的健康状态和功能可用性。治理端口提供三个关键端点：`http://localhost:9003/health`用于健康检查，返回服务的运行状态；`http://localhost:9003/metrics`暴露Prometheus格式的监控指标，包括请求量、延迟、错误率等关键性能数据；可视化监控可通过Grafana访问`http://localhost:3000`，预置的监控面板已配置好常用的监控视图。分布式追踪功能通过Zipkin界面`http://localhost:9411`查看请求的完整调用链路，帮助定位性能瓶颈和异常点。

Sources: [docs/启动.md](docs/启动.md#L106-L117)

## 常用命令速查表

为了提高开发效率，Makefile封装了多个常用命令，覆盖代码质量检查、测试执行、服务管理等场景。以下是核心命令的快速参考：

| 命令 | 功能说明 | 使用场景 |
|------|---------|---------|
| make setup | 安装开发工具链 | 首次克隆项目后执行 |
| make fmt | 格式化代码 | 提交代码前执行 |
| make tidy | 整理Go模块依赖 | 添加或删除依赖后执行 |
| make lint | 代码规范检查 | 提交前质量检查 |
| make ut | 运行单元测试 | 验证代码逻辑正确性 |
| make e2e | 运行集成测试 | 验证整体功能完整性 |
| make run_platform | 完整流程启动平台 | 首次运行或完整测试 |
| make run_platform_only | 仅启动平台服务 | 开发调试过程中快速重启 |
| make grpc | 生成gRPC代码 | 修改proto文件后执行 |
| make gen | 生成通用代码 | 添加新的生成指令后执行 |

Sources: [Makefile](Makefile#L1-L74)

## 故障排查指南

启动过程中可能遇到的常见问题主要集中在端口冲突、数据库连接失败和服务就绪超时三个方面。端口冲突问题通常发生在本地已运行Kubernetes或同类服务时，解决方案是停止冲突服务或修改Docker Compose中的端口映射。数据库连接失败时，需要检查MySQL容器状态是否正常、配置文件中的连接参数是否正确、以及用户权限是否已正确初始化——您可以通过`docker logs`命令查看容器日志定位具体原因。服务就绪超时问题多发生于硬件资源不足的场景，Docker容器启动较慢导致15秒的等待时间不够充分，此时可以手动增加sleep时间或分步启动服务。

Sources: [docs/启动.md](docs/启动.md#L119-L150)

## 下一步探索

完成平台快速启动后，建议您按照以下路径深入学习系统架构和核心功能：首先阅读[开发环境配置](3-kai-fa-huan-jing-pei-zhi)了解工具链的详细配置方法；然后通过[项目目录结构](4-xiang-mu-mu-lu-jie-gou)理解各模块的职责边界；随后深入[领域驱动设计架构](5-ling-yu-qu-dong-she-ji-jia-gou)掌握系统设计理念；最后根据兴趣选择[通知发送领域](7-tong-zhi-fa-song-ling-yu)或[容灾切换机制](14-rong-zai-qie-huan-ji-zhi)等专题进行深度学习。