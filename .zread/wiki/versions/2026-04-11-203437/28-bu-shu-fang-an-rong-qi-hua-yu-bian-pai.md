通知平台采用**容器化部署**与**微服务编排**架构，通过 Docker Compose 实现本地开发环境的快速搭建，支持完整的技术栈服务依赖管理。平台基于 Ego 框架构建，提供 gRPC 服务、治理端口、定时任务等多维度的部署能力，确保服务在不同环境中的一致性与可移植性。

## 容器编排架构

平台采用多服务编排模式，将基础设施组件统一纳入容器管理。核心服务架构通过 Docker Compose 定义了**数据存储层**（MySQL、Redis）、**消息中间件**（Kafka、Etcd）、**监控可观测体系**（Prometheus、Grafana、Zipkin、ELK Stack）三大类共 9 个服务组件。每个服务通过健康检查机制确保启动顺序与可用性，MySQL 配置了 15 次重试的健康检查探针，间隔 2 秒执行一次，有效避免服务未就绪时的连接失败问题。

```mermaid
graph TD
    subgraph Storage["数据存储层"]
        MySQL["MySQL 8.0.29<br/>端口: 13316"]
        Redis["Redis (RedisBloom)<br/>端口: 6379"]
    end
    
    subgraph Middleware["消息中间件"]
        Kafka["Kafka 3.7.0<br/>端口: 9092/9094"]
        Etcd["Etcd v3.5.9<br/>端口: 12379/12380"]
    end
    
    subgraph Observability["可观测体系"]
        Prometheus["Prometheus<br/>端口: 9090"]
        Grafana["Grafana 10.2.0<br/>端口: 3000"]
        Zipkin["Zipkin<br/>端口: 9411"]
        ES["Elasticsearch 8.8.0<br/>端口: 9200"]
        Logstash["Logstash 8.8.0<br/>端口: 5001/9600"]
        Kibana["Kibana 8.8.0<br/>端口: 5601"]
    end
    
    subgraph Platform["通知平台服务"]
        App["notification-platform<br/>gRPC: 9002<br/>Governor: 9003"]
    end
    
    App --> MySQL
    App --> Redis
    App --> Kafka
    App --> Etcd
    App --> Zipkin
    Prometheus --> App
    Logstash --> ES
    Kibana --> ES
```

编排配置定义了独立的 Docker 网络与持久化存储卷，Elasticsearch 数据通过 `esdata` 卷持久化，MySQL 初始化脚本通过卷映射自动执行数据库建表操作。Kafka 采用 KRaft 模式替代传统 ZooKeeper 方案，简化了集群管理复杂度。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L1-L121)

## 服务启动与依赖管理

平台通过 Makefile 封装了标准化的部署流程，提供四级启动模式：**环境初始化**（setup）、**单独运行**（run_platform_only）、**完整运行**（run_platform）、**集成测试**（e2e）。完整运行模式会先清理旧容器、启动基础服务、等待 15 秒就绪时间后再启动应用，确保 MySQL 健康检查通过后再建立连接。

应用入口通过 Ego 框架统一管理生命周期，主函数初始化 Zipkin 链路追踪、gRPC 服务器、定时任务三大核心组件。Governor 治理端口（9003）提供健康检查、指标暴露、配置查看等运维能力，gRPC 端口（9002）承载业务流量。服务启动流程采用优雅关闭模式，确保 Tracer 数据完整上报后再退出进程。

| 启动命令 | 用途 | 依赖服务 | 备注 |
|---------|------|---------|------|
| `make setup` | 初始化开发环境 | 无 | 安装 golangci-lint、wire、buf 等工具链 |
| `make run_platform_only` | 单独运行应用 | 需手动启动 | 适用于调试阶段快速重启 |
| `make run_platform` | 完整运行栈 | 自动启动 | 包含数据库、中间件、监控全栈服务 |
| `make e2e` | 集成测试 | 自动启停 | 执行后自动清理容器与卷 |

Sources: [Makefile](Makefile#L1-L74), [main.go](cmd/platform/main.go#L1-L42)

## 配置管理与环境隔离

配置文件采用 YAML 格式，通过 Ego 框架的配置中心能力支持**多环境隔离**。核心配置项包括数据源连接串、服务端口、链路追踪端点、定时任务调度规则等 11 个配置块。MySQL 连接串配置了超时控制（1 秒连接超时、3 秒读写超时）与性能优化参数（multiStatements、interpolateParams），在高并发场景下避免连接池耗尽问题。

分库分表调度器配置展示了批处理性能调优思路：初始批次大小 100，动态调整范围 [50, 200]，调整步长 5，冷却期 5 秒。错误事件检测通过 BitRing 算法（容量 128）记录错误模式，当错误率达到 80% 阈值或连续 3 次失败时触发降级策略。定时任务配置了配额月度重置（每月 1 日执行）与本地缓存刷新（每分钟执行）两个调度规则。

Sources: [config.yaml](config/config.yaml#L1-L68)

## 可观测性集成

平台集成**全链路监控体系**，采用 Prometheus + Grafana 组合实现指标采集与可视化。Prometheus 配置开启远程写入能力，支持高基数标签场景。Zipkin 作为分布式链路追踪后端，通过应用内配置的服务名称自动关联调用拓扑。ELK Stack 通过 Logstash 采集应用日志，映射本地 logs 目录到容器，管道配置文件独立管理解析规则。

服务治理端口提供标准化的运维接口：`/debug/vars` 暴露运行时指标、`/health` 接受健康检查、`/ready` 判断服务就绪状态。监控系统通过 Docker 网络自动发现服务端点，无需额外配置服务发现机制。Grafana 导入预置仪表盘配置文件，开箱展示核心业务指标（通知成功率、渠道延迟、配额使用量等）。

Sources: [test_docker_compose.yml](scripts/test_docker_compose.yml#L85-L95), [main.go](cmd/platform/main.go#L22-L28)

## 部署工具链与开发工作流

项目通过 `scripts/setup.sh` 脚本自动化配置开发环境，安装 6 个核心工具：代码质量检查、代码格式化、Mock 生成、依赖注入、Protocol Buffers 编译。Git Hooks 自动注入 pre-commit 与 pre-push 钩子，在提交阶段执行格式化检查与单元测试，拦截不符合规范的代码入库。

开发工作流遵循"配置驱动"理念，修改 proto 文件后执行 `make grpc` 生成 gRPC 代码，修改接口定义后执行 `make gen` 生成 Mock 实现。集成测试通过 Docker Compose 标签隔离环境，`-p notification-platform` 参数确保测试容器与开发容器互不干扰。基准测试命令 `make bench` 支持性能回归检测，输出内存分配与执行时间数据。

Sources: [setup.sh](scripts/setup.sh#L1-L33), [Makefile](Makefile#L41-L55)

## 后续阅读

掌握了容器化部署方案后，建议继续探索以下主题：

- **[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi)**：深入了解 Prometheus 指标设计与 Grafana 仪表盘配置
- **[配置管理：动态配置与热更新](27-pei-zhi-guan-li-dong-tai-pei-zhi-yu-re-geng-xin)**：学习生产环境下的配置中心集成方案
- **[服务治理：注册发现与负载均衡](16-fu-wu-zhi-li-zhu-ce-fa-xian-yu-fu-zai-jun-heng)**：理解 Kubernetes 环境中的服务注册与流量管理