通知平台采用Prometheus作为核心监控系统，通过分层指标采集机制实现了从API层、业务服务层到基础设施层的全链路可观测性覆盖。系统在gRPC拦截器、发送服务、供应商管理、数据库访问以及Redis操作等关键组件中埋点，形成了以请求延迟、吞吐量、错误率和业务状态为核心的指标体系，为容量规划、性能优化和故障诊断提供量化依据。该监控体系与[分布式链路追踪](20-fen-bu-shi-lian-lu-zhui-zong)和[ELK日志管理](22-elkri-zhi-guan-li)共同构成了通知平台的可观测性三角支柱。

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L1-L14)

## 监控架构设计

通知平台的监控指标采集采用Pushgateway模式的变体架构，各服务组件通过Prometheus客户端库直接暴露`/metrics`端点，Prometheus服务器以5秒间隔主动抓取指标数据。这种设计避免了对应用代码的非侵入性破坏，同时保证了指标采集的低延迟特性。监控指标按照职责域划分为API层指标、业务层指标和基础设施层指标三大类，每类指标通过标签维度实现细粒度的查询聚合能力。例如，gRPC请求指标通过`method`标签区分不同RPC方法，通过`status`标签标识成功或失败状态，使得同一指标能够支撑多维度的性能分析场景。

```mermaid
graph TB
    subgraph "应用层"
        A[gRPC服务<br/>:9003/metrics]
        B[发送服务]
        C[供应商服务]
        D[数据库访问层]
        E[Redis客户端]
    end
    
    subgraph "指标暴露"
        F[Prometheus HTTP Handler<br/>/metrics端点]
    end
    
    subgraph "采集层"
        G[Prometheus Server<br/>:9090]
    end
    
    subgraph "可视化层"
        H[Grafana Dashboard<br/>grafana.json]
    end
    
    A --> F
    B --> F
    C --> F
    D --> F
    E --> F
    F -.5秒抓取.-> G
    G --> H
    
    style G fill:#ff6b6b,stroke:#333,stroke-width:2px
    style F fill:#4ecdc4,stroke:#333,stroke-width:2px
    style H fill:#95e1d3,stroke:#333,stroke-width:2px
```

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L9-L14)

## gRPC API层指标

gRPC拦截器承担了API层所有请求的指标采集职责，通过`MetricsInterceptor`统一拦截器实现了对每个RPC调用的自动化监控。该拦截器定义了三个核心指标：请求延迟分布、请求计数器和错误计数器，这些指标共同构成了API层的性能基线。

Sources: [metrics.go](internal/api/grpc/interceptor/metrics/metrics.go#L1-L30)

### 指标类型与用途

| 指标名称 | 类型 | 标签维度 | 用途说明 |
|---------|------|---------|---------|
| `grpc_api_duration_seconds` | Summary | method, status | 统计gRPC方法调用耗时分布，支持P50/P90/P99分位数查询 |
| `grpc_api_request_total` | Counter | method | 累计每个gRPC方法的请求总数，用于吞吐量分析 |
| `grpc_api_error_total` | Counter | method, error_type | 累计每个gRPC方法的错误次数，按错误类型细分 |

拦截器采用`prometheus.NewSummaryVec`创建延迟分布指标，该指标类型相比Histogram不需要预定义桶边界，能够自适应计算出准确分位数，适合请求耗时波动较大的微服务场景。每个指标都携带`method`标签标识具体的gRPC方法名，使得开发者能够精确识别性能瓶颈所在的具体接口。

Sources: [metrics.go](internal/api/grpc/interceptor/metrics/metrics.go#L10-L50)

### 拦截器实现机制

Metrics拦截器在被调用时启动计时器，在请求处理完成后计算耗时并记录到Summary指标，同时递增请求计数器。若请求返回错误，则额外递增错误计数器并提取错误类型作为标签值。这种设计模式确保了指标采集逻辑与业务逻辑的彻底解耦，开发者无需在业务代码中手动埋点即可获得完整的API监控数据。需要注意，拦截器的注册顺序决定了指标采集的边界，Metrics拦截器应部署在Recovery拦截器之后、业务拦截器之前，以确保即使发生panic也能记录到请求指标。

Sources: [metrics.go](internal/api/grpc/interceptor/metrics/metrics.go#L1-L80)

## 业务服务层指标

### 通知发送指标

发送服务作为通知平台的核心业务组件，实现了四维度的指标监控体系，分别覆盖发送延迟、发送量、批量发送量和发送状态。这四类指标共同支撑了发送服务的性能监控、容量规划和故障诊断能力。

Sources: [metrics_sender.go](internal/service/sender/metrics_sender.go#L1-L60)

| 指标名称 | 类型 | 标签维度 | 业务含义 |
|---------|------|---------|---------|
| `notification_send_duration_seconds` | Summary | channel, provider | 通知发送耗时分布，按渠道和供应商细分 |
| `notification_send_total` | Counter | channel, provider | 发送请求累计计数 |
| `notification_batch_send_total` | Counter | channel, provider | 批量发送累计计数 |
| `notification_sent_status_total` | Counter | channel, provider, status | 发送状态累计计数，status包含success/failure/timeout等值 |

发送指标的标签设计体现了层次化的监控思路：`channel`标签标识通知渠道类型（如短信、邮件、推送），`provider`标签标识具体的服务供应商（如阿里云、腾讯云），`status`标签标识发送结果状态。这种多维标签组合使得运维人员能够快速定位到"某渠道某供应商的发送成功率下降"或"某供应商的平均延迟升高"等具体问题。指标初始化时通过`prometheus.MustRegister`将所有指标注册到默认注册器，若指标定义冲突会导致程序启动失败，这保证了监控指标的一致性和唯一性。

Sources: [metrics_sender.go](internal/service/sender/metrics_sender.go#L25-L75)

### 供应商指标

供应商服务对第三方通知渠道的调用行为进行了独立监控，其指标体系侧重于供应商级别的性能和可用性分析。该层指标与发送服务指标的差异在于：发送服务指标关注业务层面的发送结果，而供应商指标关注基础设施层面的远程调用性能。

Sources: [provider.go](internal/service/provider/metrics/provider.go#L1-L50)

供应商指标包含三个核心类型：发送延迟分布`provider_send_duration_seconds`、发送请求计数`provider_send_total`和发送状态计数`provider_send_status_total`。这些指标的标签维度与发送服务保持一致（channel + provider + status），使得Grafana面板能够实现跨层级的指标关联分析。当供应商服务的指标出现异常升高时，可以立即判定为第三方服务质量问题，而非业务逻辑缺陷。

Sources: [provider.go](internal/service/provider/metrics/provider.go#L15-L60)

## 基础设施层指标

### 数据库访问指标

数据库访问层通过`metrics`装饰器模式对底层`sql.DB`进行包装，在每个数据库操作前后自动记录指标数据。该指标体系关注数据库层面的性能特征，主要包括请求计数和延迟分布两类核心指标。

Sources: [metrics.go](internal/pkg/database/metrics/metrics.go#L1-L40)

| 指标名称 | 类型 | 标签维度 | 监控场景 |
|---------|------|---------|---------|
| `db_request_count_total` | Counter | operation, table | 数据库操作累计计数，operation区分SELECT/INSERT/UPDATE/DELETE |
| `db_request_duration_seconds` | Summary | operation, table | 数据库操作耗时分布，用于识别慢查询和热点表 |

数据库指标的标签设计遵循可诊断原则：`operation`标签区分SQL操作类型，`table`标签标识目标数据表。通过这两个标签的组合，可以精确识别出"某表的写操作延迟升高"或"某表的查询频率激增"等异常模式。指标采集层与[数据仓库与缓存设计](11-shu-ju-cang-ku-yu-huan-cun-she-ji)中描述的DAO层解耦，确保了监控逻辑不会污染业务代码。

Sources: [metrics.go](internal/pkg/database/metrics/metrics.go#L1-L60)

### Redis操作指标

Redis客户端的指标采集机制与数据库层类似，通过包装`redis.Client`实现的指标采集中间件。由于Redis的读写性能通常远高于数据库，该层指标更多用于识别缓存命中率、连接池健康度等关键指标。

Sources: [metrics.go](internal/pkg/redis/metrics/metrics.go#L1-L40)

标签维度包含`operation`（GET/SET/DEL等Redis命令）和`key_pattern`（键名模式），使得运维人员能够识别出热点键和异常访问模式。需要注意，`key_pattern`标签应对键名进行模式化处理（如将`notification:12345`转换为`notification:*`），避免因键名基数过大导致指标爆炸问题。这种模式化处理是在指标采集层面完成的，业务代码无需感知。

Sources: [metrics.go](internal/pkg/redis/metrics/metrics.go#L1-L50)

## Prometheus配置与部署

通知平台的Prometheus配置文件定义了两个抓取任务：`prometheus`任务监控Prometheus自身的健康状态，`notification-platform`任务以5秒间隔抓取应用暴露的指标。抓取目标配置为`host.docker.internal:9003`，其中`9003`端口是应用暴露的gRPC服务端口，`/metrics`路径由Prometheus客户端库自动注册的HTTP处理器提供。

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L1-L14)

配置文件中的`scrape_interval: 5s`参数设置了对通知平台的抓取频率，这个值应在监控精度和Prometheus负载之间进行权衡。对于生产环境，建议保持5秒到15秒之间的抓取间隔，过短的间隔会导致Prometheus存储压力增大，过长的间隔会影响告警的及时性。Prometheus数据的存储和查询与[ELK日志管理](22-elkri-zhi-guan-li)中的日志系统形成互补，前者聚焦于结构化的数值指标，后者聚焦于文本化的日志事件。

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L9-L14)

## 指标注册与初始化

指标注册流程发生在应用启动阶段，通过依赖注入框架Wire自动完成。每个组件的构造函数中会声明指标变量并调用`prometheus.MustRegister`进行注册，Wire框架负责将这些初始化逻辑编排到应用启动流程中。若指标名称冲突或标签定义不一致，`MustRegister`会触发panic导致应用启动失败，这种快速失败策略保证了监控指标的正确性。

Sources: [wire.go](cmd/platform/ioc/wire.go#L1-L30)

这种嵌入到IoC容器的指标初始化模式具有明显的架构优势：指标实例与业务组件的生命周期绑定，避免了全局变量的滥用；通过依赖注入机制，测试环境可以注入Mock指标实现，实现业务逻辑的单元测试隔离。指标定义与业务逻辑的紧密关联也使得代码审查时能够同步审查监控覆盖度，确保新增功能不会遗漏指标埋点。

Sources: [app.go](internal/ioc/app.go#L1-L50)

## Grafana可视化集成

项目提供了预配置的Grafana Dashboard定义文件，该文件定义了监控面板的可视化布局和PromQL查询语句。Dashboard通常包含API性能概览、发送服务监控、供应商健康度、数据库/Redis性能等多个面板，每个面板通过图表组件展示实时指标数据。

Sources: [grafana.json](scripts/prometheus/grafana.json#L1-L50)

Grafana面板的典型配置包括：面板标题、数据源配置、查询语句和可视化类型。对于Summary类型的指标，查询语句常使用`histogram_quantile`函数计算分位数，例如`histogram_quantile(0.99, rate(grpc_api_duration_seconds_sum[5m]))`表示计算99分位延迟。Dashboard的JSON定义文件应纳入版本控制系统管理，便于团队成员共享监控视角和告警规则。

Sources: [grafana.json](scripts/prometheus/grafana.json#L1-L100)

## 监控指标最佳实践

通知平台的Prometheus指标体系在设计时遵循了RED方法论，该方法论针对微服务监控定义了三个核心维度：Rate（请求速率）、Errors（错误率）、Duration（延迟）。gRPC拦截器、发送服务和供应商服务的指标定义都严格遵循了这一模式，使得监控面板能够通过统一的模板展示各层级的性能数据。

在指标命名规范方面，通知平台遵循Prometheus官方推荐的命名约定：指标名称使用下划线分隔的小写形式，单位统一添加到名称末尾（如`_seconds`、`_total`），Counter类型指标必须以`_total`结尾。这些命名规范保证了指标的自解释性，使得新加入团队的开发者能够快速理解指标含义。对于需要跨系统监控的团队，建议参考[ Prometheus监控指标](21-prometheus监控指标)的命名规范进行统一设计。