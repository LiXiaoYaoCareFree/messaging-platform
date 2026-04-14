通知平台采用**领域驱动设计（DDD）分层架构**，通过清晰的职责边界和依赖方向，实现业务逻辑的高度内聚与技术实现的低耦合。系统从上至下分为 API 接入层、业务服务层、领域模型层、数据访问层和基础设施层，每一层专注于特定职责，通过依赖注入实现层间解耦，为亿级流量场景下的高并发处理、业务扩展与维护演进奠定坚实的架构基础。

Sources: [main.go](cmd/platform/main.go#L16-L41)

## 分层架构设计

系统遵循 DDD 分层架构理念，将复杂业务系统分解为职责单一的多个层次，通过严格的依赖规则确保架构的清晰性和可维护性。API 接入层负责请求解析、参数校验和协议转换；业务服务层编排业务流程、协调领域对象；领域模型层封装核心业务规则和状态；数据访问层实现持久化细节；基础设施层提供技术支撑能力。这种分层设计使得业务逻辑与技术实现分离，便于独立演进和测试验证。

```mermaid
graph TB
    subgraph "API 接入层 (API Layer)"
        A1[gRPC Server<br/>协议转换/参数校验]
        A2[HTTP Handler<br/>RESTful 接口]
        A3[Interceptors<br/>限流/熔断/追踪]
    end
    
    subgraph "业务服务层 (Service Layer)"
        S1[NotificationService<br/>通知编排服务]
        S2[SchedulerService<br/>调度策略服务]
        S3[ProviderService<br/>渠道提供商服务]
        S4[TemplateService<br/>模板渲染服务]
    end
    
    subgraph "领域模型层 (Domain Layer)"
        D1[Notification<br/>通知聚合根]
        D2[Template<br/>模板实体]
        D3[Provider<br/>渠道提供商]
        D4[Quota<br/>配额限制]
    end
    
    subgraph "数据访问层 (Repository Layer)"
        R1[NotificationRepository<br/>通知持久化]
        R2[TemplateRepository<br/>模板持久化]
        R3[CacheRepository<br/>缓存访问]
        R4[DAO<br/>数据库操作]
    end
    
    subgraph "基础设施层 (Infrastructure Layer)"
        I1[DB/Redis/Etcd<br/>存储中间件]
        I2[MQ<br/>消息队列]
        I3[Tracer/Metrics<br/>可观测性]
        I4[Config<br/>配置管理]
    end
    
    A1 --> S1
    A2 --> S1
    A3 --> A1
    S1 --> D1
    S2 --> D1
    S3 --> D3
    S4 --> D2
    D1 --> R1
    D2 --> R2
    D3 --> R1
    R1 --> I1
    R2 --> I1
    R3 --> I1
```

**依赖方向规则**：上层依赖下层，下层对上层无感知。领域模型层作为核心，不依赖任何外层，确保业务逻辑的纯粹性和可测试性。基础设施层通过接口抽象实现依赖倒置，使得数据库、缓存等技术选型可替换而不影响业务代码。

Sources: [internal目录结构](internal#L1-L27)

## API 接入层：协议适配与流量管控

API 接入层作为系统的门面，承担协议适配、流量管控和安全防护三重职责。系统同时支持 gRPC 和 HTTP 两种协议，gRPC 用于内部微服务间的高效通信，HTTP 用于对外提供 RESTful API。拦截器链模式实现了横切关注点的模块化管理，包括 JWT 鉴权、限流熔断、链路追踪、幂等性校验等，每个拦截器专注于单一职责，通过配置灵活组合形成完整的请求处理管道。

| 拦截器类型 | 职责说明 | 技术实现 |
|----------|---------|---------|
| **JWT 鉴权** | Token 验证与身份识别 | JWT 签名验证、Claims 提取 |
| **限流控制** | 保护系统免受过载冲击 | 令牌桶/漏桶算法、分布式限流 |
| **熔断降级** | 防止级联故障扩散 | 熔断器状态机、降级响应 |
| **链路追踪** | 分布式请求链路可视化 | OpenTelemetry、TraceID 传播 |
| **幂等性校验** | 防止重复提交 | 唯一键检查、去重机制 |
| **超时控制** | 避免资源长时间占用 | Context 超时传播 |

```mermaid
sequenceDiagram
    participant Client as 客户端
    participant JWT as JWT拦截器
    participant Limit as 限流拦截器
    participant Circuit as 熔断拦截器
    participant Trace as 追踪拦截器
    participant Server as gRPC服务
    
    Client->>JWT: 请求 + Token
    JWT->>JWT: 验证签名/提取身份
    JWT->>Limit: 通过验证
    Limit->>Limit: 检查限流配额
    alt 限流触发
        Limit-->>Client: 429 Too Many Requests
    else 通过限流
        Limit->>Circuit: 继续处理
        Circuit->>Circuit: 检查熔断状态
        alt 熔断开启
            Circuit-->>Client: 503 Service Unavailable
        else 熔断关闭
            Circuit->>Trace: 继续处理
            Trace->>Trace: 创建Span/传播TraceID
            Trace->>Server: 业务处理
            Server-->>Trace: 响应结果
            Trace-->>Circuit: 返回响应
            Circuit-->>Limit: 返回响应
            Limit-->>JWT: 返回响应
            JWT-->>Client: 最终响应
        end
    end
```

gRPC 服务通过依赖注入容器初始化，拦截器链在服务启动时按顺序组装，确保请求按照"认证→限流→熔断→追踪→业务"的流程依次处理。这种拦截器模式将横切关注点与业务逻辑完全分离，新增功能只需添加拦截器而无需修改业务代码，符合开闭原则。

Sources: [gRPC服务定义](internal/api/grpc/server.go#L1-L50) | [拦截器目录](internal/api/grpc/interceptor#L1-L10)

## 业务服务层：流程编排与业务协调

业务服务层是系统业务逻辑的核心编排层，负责协调多个领域对象完成复杂业务流程。通知服务作为核心服务，封装了通知发送的完整生命周期管理，包括通知创建、状态流转、调度策略选择和超时处理。服务层通过依赖注入获取领域对象和基础设施组件，专注于业务流程编排而不涉及技术实现细节，保证业务逻辑的清晰性和可维护性。

| 服务模块 | 核心职责 | 关键能力 |
|---------|---------|---------|
| **NotificationService** | 通知编排与生命周期管理 | 创建通知、状态转换、异步回调处理 |
| **SchedulerService** | 发送调度策略管理 | 立即发送、定时发送、批量聚合 |
| **ProviderService** | 渠道提供商管理 | 渠道选择、降级策略、负载均衡 |
| **TemplateService** | 模板解析与渲染 | 模板缓存、参数渲染、版本管理 |
| **QuotaService** | 配额控制与限流 | 配额检查、用量统计、超限处理 |

服务层通过接口抽象领域依赖，遵循依赖倒置原则，使得业务逻辑可以独立于具体实现进行测试和演进。领域对象通过构造函数注入到服务中，服务间通过事件机制解耦，避免过度依赖导致的紧耦合问题。

Sources: [通知服务实现](internal/service/notification/notification.go#L1-L100) | [服务目录结构](internal/service#L1-L11)

## 领域模型层：业务核心与领域抽象

领域模型层封装了系统的核心业务逻辑和业务规则，是整个架构中最稳定的部分。通知作为聚合根，管理着接收者、模板、发送策略、状态等业务属性和行为。领域对象不仅是数据容器，更包含业务验证、状态转换和业务计算等行为方法，体现充血模型设计理念。领域模型不依赖任何外部框架和技术实现，确保业务逻辑的纯粹性和可测试性。

| 领域对象 | 业务含义 | 核心属性与行为 |
|---------|---------|----------|
| **Notification** | 通知聚合根 | 状态机转换、发送时间计算、业务校验 |
| **Template** | 模板实体 | 版本管理、参数渲染、内容生成 |
| **Provider** | 渠道提供商 | 渠道路由、降级配置、容量限制 |
| **Quota** | 配额限制 | 配额检查、用量扣减、超限判断 |
| **SendStrategy** | 发送策略 | 立即发送、定时发送、批量策略抽象 |

通知实体实现了完整的状态机模型，状态包括 PREPARE（准备中）、PENDING（待发送）、SENDING（发送中）、SUCCEEDED（成功）、FAILED（失败）、CANCELED（已取消）。每个状态转换都通过领域方法封装，确保业务规则的完整性和一致性。发送策略通过策略模式抽象，支持立即发送、定时发送和批量发送等多种策略，领域对象根据策略类型计算出实际的发送时间窗口。

Sources: [通知领域模型](internal/domain/notification.go#L14-L71) | [领域模型目录](internal/domain#L1-L11)

## 数据访问层：持久化抽象与缓存策略

数据访问层采用 Repository 模式，将数据持久化细节封装在仓储接口背后，业务层只依赖抽象接口而不关心具体的数据库实现。系统采用分库分表策略应对亿级数据量，通过 DAO 层实现分片路由和 SQL 生成。缓存层采用多级缓存架构，本地缓存用于高频热点数据，Redis 缓存用于分布式共享数据，通过缓存失效策略保证数据一致性。

```mermaid
graph LR
    subgraph "Repository 接口层"
        R1[NotificationRepository]
        R2[TemplateRepository]
        R3[CacheRepository]
    end
    
    subgraph "数据访问实现"
        D1[NotificationDAO<br/>分库分表路由]
        D2[TemplateDAO<br/>模板查询]
        D3[LocalCache<br/>本地缓存]
        D4[RedisCache<br/>分布式缓存]
    end
    
    subgraph "存储设施"
        S1[(MySQL集群<br/>分库分表)]
        S2[(Redis集群<br/>分布式缓存)]
    end
    
    R1 --> D1
    R2 --> D2
    R3 --> D3
    R3 --> D4
    D1 --> S1
    D2 --> S1
    D3 --> D2
    D4 --> S2
```

Repository 接口定义了领域对象的增删改查操作，DAO 层负责将领域对象转换为数据库记录并处理分片逻辑。分库分表策略根据业务 ID 进行哈希路由，确保同一业务的通知记录分布在同一分片，支持高效的范围查询和聚合统计。缓存层通过 Read-Through 和 Write-Through 策略，在保证性能的同时维护缓存与数据库的一致性。

Sources: [通知仓储实现](internal/repository/notification.go#L1-L50) | [数据访问层结构](internal/repository#L1-L14)

## 基础设施层：技术支撑与能力复用

基础设施层提供系统运行所需的技术支撑能力，包括数据库连接池、Redis 客户端、消息队列、分布式锁、配置中心、链路追踪等。这些基础设施组件通过依赖注入容器统一管理和初始化，业务代码通过接口与基础设施交互，实现技术选型的可替换性。基础设施层还包含大量通用工具包，如批量处理器、环形缓冲、幂等性控制、重试机制等，为上层提供开箱即用的技术能力。

| 基础设施组件 | 技术选型 | 核心能力 |
|------------|---------|---------|
| **数据库访问** | MySQL + sqlx | 连接池管理、分库分表、慢查询监控 |
| **缓存系统** | Redis + 本地缓存 | 多级缓存、分布式锁、限流计数器 |
| **消息队列** | MQX | 异步解耦、削峰填谷、可靠投递 |
| **服务治理** | Etcd + Registry | 服务注册发现、配置中心、分布式协调 |
| **可观测性** | OpenTelemetry + Prometheus | 链路追踪、指标采集、日志聚合 |
| **并发工具** | RingBuffer + BatchProcessor | 高性能缓冲、批量聚合、并发控制 |

基础设施层的组件通过 IoC 容器按依赖顺序初始化，确保数据库、缓存、消息队列等组件在服务启动前准备就绪。配置管理支持动态配置热更新，通过监听配置中心的变化事件实时调整系统行为，无需重启服务即可生效配置变更。

Sources: [依赖注入容器](internal/ioc/app.go#L1-L27) | [基础设施组件](internal/ioc#L1-L14)

## 依赖注入与装配机制

系统采用依赖注入模式管理组件生命周期和依赖关系，通过 IoC 容器实现组件的自动装配。`App` 结构体聚合了 gRPC 服务、后台任务和定时任务三大核心组件，应用启动时按依赖拓扑顺序初始化各层组件：基础设施组件（DB/Redis/Etcd）先行初始化，然后是 Repository 层，接着是 Service 层，最后是 API 层。这种自底向上的初始化顺序确保依赖关系正确建立，避免循环依赖问题。

```mermaid
graph TB
    subgraph "启动流程"
        A[ego应用框架] --> B[初始化Tracer]
        B --> C[装配IoC容器]
        C --> D[启动后台任务]
        D --> E[启动gRPC服务]
        E --> F[启动定时任务]
        F --> G[服务就绪]
    end
    
    subgraph "IoC 装配顺序"
        C1[基础设施组件<br/>DB/Redis/Etcd]
        C2[Repository 层<br/>DAO/Cache]
        C3[Domain 服务<br/>Domain Service]
        C4[Business 服务<br/>Application Service]
        C5[API 层<br/>gRPC Server]
        C1 --> C2
        C2 --> C3
        C3 --> C4
        C4 --> C5
    end
```

后台任务机制支持长时间运行的异步处理任务，如发送超时检测、事务状态回查、配额异步同步等，这些任务在独立的 goroutine 中运行，与主服务进程并行执行。定时任务通过 Cron 表达式配置，用于周期性执行统计汇总、数据清理、配额重置等运维任务。IoC 容器通过构造函数注入将依赖传递给组件，组件间解耦使得单元测试可以通过 Mock 对象替换真实依赖。

Sources: [应用启动入口](cmd/platform/main.go#L16-L41) | [IoC 容器定义](internal/ioc/app.go#L15-L27)

## 架构演进与扩展方向

分层架构为系统的未来演进提供了清晰的方向和边界。业务扩展方向上，可以通过新增领域对象和服务模块支持新的业务场景；技术升级方向上，基础设施层组件可以无缝替换为更优方案；性能优化方向上，可以在各层引入缓存、批量处理和异步化策略提升吞吐能力。DDD 分层架构的稳定性保证了系统在需求变化和技术演进中保持架构的清晰性和可维护性，为亿级流量通知平台的长期发展奠定坚实基础。