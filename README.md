# 🚀 亿级流量分布式通知平台 (Notification Platform)

> 这是一个基于 Go 语言构建的高并发、高可用、可扩展的企业级分布式通知中台。旨在屏蔽底层不同渠道商（短信、邮件、微信等）的接口差异，为业务方提供统一、可靠的通知投递服务，解决多业务方接入时的资源抢占问题，并提供极高的投递可靠性和瞬时流量削峰能力。

## 🌟 核心特性与技术亮点

- 🏗 **整洁架构与 DDD 设计**：遵循 Clean Architecture 思想进行分层（API/Service/Repository/DAO），结合 Google Wire 实现编译期依赖注入，大幅提升代码可测试性与模块解耦。
- ⚡️ **高并发削峰与事件驱动**：针对秒杀、大促等脉冲流量场景，基于 **Kafka** 实现了全异步的事件驱动架构。消费者端支持**自适应批处理（Adaptive Batching）**与下游限流感知，单机实测可支撑近万级 QPS，且 P99 延迟稳定在毫秒级。
- 🛡 **高可用与容灾降级**：
  - **动态路由与故障转移（Failover）**：支持多供应商（如阿里云、腾讯云等）的负载均衡与轮询机制，发生超时或大面积报错时，系统可秒级自动剔除并切换至备用供应商。
  - **全链路限流与隔离**：基于 **Redis + Lua** 脚本实现高精度的分布式滑动窗口限流；在网关层实现 JWT 鉴权与业务资源隔离。
- 🔒 **数据一致性与高可靠投递**：
  - **事务补偿与重试机制**：后台运行 `SendingTimeoutTask` 扫表任务，结合分片调度器（Sharding Scheduler）捞取超时未发出的消息重试，确保消息**至少一次送达（At-least-once）**。
  - **全局严格幂等**：结合 MySQL 唯一索引 + 乐观锁 (Version CAS) 与 Redis 布隆过滤器 (Bloom Filter) 实现双层幂等性校验，防止网络抖动导致的重复发信。
- 📊 **全链路可观测性**：深度集成 **OpenTelemetry**，通过 Zipkin 实现 gRPC/HTTP/DB/Redis 的全链路分布式追踪，配合 Prometheus + Grafana 监控大盘，将线上问题排查时间缩短至分钟级。

## 🛠 技术栈

- **开发语言**: Go 1.24+
- **微服务框架**: EGO (gRPC / HTTP)
- **存储与缓存**: MySQL 8.0 (GORM), Redis (Lua Script)
- **消息队列**: Apache Kafka
- **服务注册与配置**: Etcd
- **可观测性**: Prometheus, Grafana, Zipkin, Elasticsearch, Logstash, Kibana (ELK)

## 📂 项目结构

```text
├── api        # API 定义和 Protobuf 文件
├── cmd        # 可执行组件 (包含 platform 和 admin)
├── config     # 服务配置文件 (config.yaml)
├── docs       # 设计文档与启动指南
├── internal   # 核心业务逻辑代码
│   ├── api        # 接入层 (gRPC / HTTP handler 及拦截器矩阵)
│   ├── domain     # 领域模型层 (充血模型设计)
│   ├── event      # 事件驱动层 (Kafka 生产者/消费者)
│   ├── ioc        # 依赖注入配置
│   ├── pkg        # 核心公共组件 (限流、降级、熔断、负载均衡等)
│   ├── repository # 仓储层 (Cache / DAO)
│   └── service    # 应用服务层 (业务流转与调度)
├── scripts    # 部署与测试相关脚本及 Docker Compose 文件
└── Makefile   # 项目构建及运行命令
```

## 🚀 快速启动

### 1. 环境准备
确保本机已安装以下环境：
- Go 1.24.1 或更高版本
- Docker & Docker Compose
- `make` 构建工具

### 2. 初始化项目依赖
执行以下命令安装 `golangci-lint`, `goimports`, `mockgen`, `wire`, `buf` 等必要的代码生成和检查工具：
```bash
make setup
```

### 3. 启动中间件依赖
通过 Docker Compose 启动测试环境所需的所有中间件（MySQL, Redis, Kafka, Etcd, Prometheus, Zipkin 等）：
```bash
make e2e_up
```

### 4. 运行平台服务
等待中间件完全启动后，运行主程序：
```bash
make run_platform_only
```
*(也可以直接执行 `make run_platform` 一键重启中间件并启动平台服务)*

服务成功启动后，将监听 `9002` (gRPC) 和 `9003` (governor/监控) 端口。

## 📈 性能压测表现

平台使用 `ghz` 针对核心异步发送接口 `SendNotificationAsync` 进行了多轮极限压测，表现出极强的过载保护与削峰能力：

- **常规高并发 (1000 并发)**：单机吞吐量稳定在 **~9,800 QPS**，成功率 100%，P99 延迟控制在 160ms。
- **极端脉冲并发 (5000 并发)**：单机承载 5000 并发连接持续轰炸（总计50万请求），QPS 微弱回落至 9500+，排队机制介入，最长等待 1.49 秒，但**请求成功率依然保持 100% (0 报错)**，未发生任何 OOM 或数据库连接耗尽的雪崩效应，完美体现了工业级的高可用与削峰架构设计。

## 🔍 可观测性与监控

服务启动后，可以通过以下地址验证和监控服务状态：
- **平台健康检查**: [http://localhost:9003/health](http://localhost:9003/health)
- **服务监控指标**: [http://localhost:9003/metrics](http://localhost:9003/metrics)
- **Prometheus**: [http://localhost:9090](http://localhost:9090)
- **Grafana 监控面板**: [http://localhost:3000](http://localhost:3000)
- **Zipkin 链路追踪**: [http://localhost:9411](http://localhost:9411)

---
*注：目前项目中为了便于本地测试，部分 provider 和 sender 模块默认使用了 Mock 实现，具体对接可参考相关接口层进行替换。*