通知平台采用**领域驱动设计（DDD）**作为核心架构理念，将复杂的业务逻辑沉淀到领域模型中，通过清晰的分层架构实现关注点分离。系统的核心价值在于构建了一个以"通知发送"为中心的领域模型，将技术复杂度与业务复杂度解耦，使代码结构能够持续演进而不失清晰度。

## 领域模型的核心构建

平台的领域模型围绕**通知生命周期**进行组织，核心聚合根为 `Notification`，它封装了通知发送的完整业务语义。领域对象不仅仅是数据容器，更承载着业务规则和验证逻辑，体现了DDD"充血模型"的设计哲学。

`Notification` 聚合根包含通知的全生命周期属性：唯一标识、业务标识、接收者列表、发送渠道、模板关联、发送状态、时间窗口及发送策略配置。其设计遵循**不变性约束**原则，通过 `Validate()` 方法确保业务规则的一致性执行——业务ID必须大于0、Key不能为空、接收者列表不能为空、渠道必须有效、模板信息必须完整且包含渲染参数。这种设计将验证逻辑内聚到领域对象内部，而非散落在应用服务或控制器中。

**发送策略**作为关键领域概念，通过 `SendStrategyConfig` 值对象体现策略模式的精髓。系统支持五种发送策略类型：立即发送（IMMEDIATE）、延迟发送（DELAYED）、定时发送（SCHEDULED）、时间窗口发送（TIME_WINDOW）和截止日期发送（DEADLINE）。每种策略通过 `SendTimeWindow()` 方法计算最早和最晚发送时间，为调度系统提供时间边界约束。这个值对象的存在使得通知发送的时间语义显式化，避免了原始时间参数的混乱传递。

Sources: [notification.go](internal/domain/notification.go#L26-L76), [send_notification.go](internal/domain/send_notification.go#L11-L58)

### 值对象体系与枚举设计

领域模型中的值对象采用**类型安全**的设计方式，通过类型别名和常量枚举的结合实现业务语义的精确表达。以 `Channel` 渠道类型为例，定义了三种渠道：短信（SMS）、邮件（EMAIL）和站内信（IN_APP），并通过 `IsValid()`、`IsSMS()`、`IsEmail()` 等方法提供业务判断能力。这种设计避免了魔法字符串的滥用，使代码具备自文档化特性。

`SendStatus` 状态枚举定义了通知的六种状态：准备中（PREPARE）、已取消（CANCELED）、待发送（PENDING）、发送中（SENDING）、发送成功（SUCCEEDED）和发送失败（FAILED）。状态机的设计隐藏在领域服务中，但状态转换规则通过状态值的不可变性得到保障。`ProviderStatus` 则定义了供应商的两种状态：激活（ACTIVE）和非激活（INACTIVE），支持动态的供应商管理。

Sources: [notification.go](internal/domain/notification.go#L13-L24), [provider.go](internal/domain/provider.go#L37-L57)

### 供应商与渠道的领域关系

`Provider` 供应商领域模型表达的是**能力提供者**的概念，它封装了第三方通知服务供应商的所有必要信息：API入口地址、认证密钥、配额限制、权重配置等。供应商通过 `Channel` 属性与渠道类型关联，一个供应商只能服务于一种渠道类型，这种约束通过 `Validate()` 方法进行强制校验。

供应商的设计体现了**配额管理**和**负载均衡**的领域需求。`QPSLimit` 和 `DailyLimit` 属性定义了供应商的调用限制，`Weight` 属性则在多供应商选择场景中参与权重计算。这些属性不仅仅是配置数据，更是领域规则的一部分：权重和限制必须大于0，这是业务约束，而非技术约束。

Sources: [provider.go](internal/domain/provider.go#L60-L107)

## 分层架构的设计策略

平台采用**四层架构**模式：接口层、应用层、领域层和基础设施层。这种分层并非简单的代码组织方式，而是**依赖倒置原则**的具体实践。外层依赖内层，内层不依赖外层，领域层处于架构的核心位置，独立于技术实现细节。

```mermaid
graph TB
    subgraph "接口层 Interface Layer"
        API[HTTP/gRPC API]
        Event[事件处理器]
    end
    
    subgraph "应用层 Application Layer"
        Service[应用服务 Service]
        Scheduler[调度器 Scheduler]
    end
    
    subgraph "领域层 Domain Layer"
        Notification[通知聚合 Notification]
        Provider[供应商 Provider]
        Template[模板 Template]
        Strategy[发送策略 Strategy]
    end
    
    subgraph "基础设施层 Infrastructure Layer"
        Repository[仓库 Repository]
        DAO[数据访问 DAO]
        Cache[缓存 Cache]
        MQ[消息队列 MQ]
    end
    
    API --> Service
    Event --> Service
    Service --> Notification
    Service --> Provider
    Service --> Template
    Scheduler --> Strategy
    Service --> Repository
    Repository --> DAO
    Repository --> Cache
    Service --> MQ
```

基础设施层通过**仓库模式**向上层提供领域对象的持久化和查询能力。`Repository` 接口定义在领域层，实现在基础设施层，这种设计实现了领域逻辑对存储技术的透明。DAO（Data Access Object）模式进一步封装了数据库操作的细节，支持分库分表等复杂的存储策略。

Sources: [notification.go](internal/repository/notification.go), [provider.go](internal/repository/provider.go)

### 应用服务层的编排职责

应用服务层位于接口层和领域层之间，承担着**用例编排**的职责。它不包含业务规则，而是协调领域对象完成业务目标。以 `service/notification` 包为例，它负责接收接口层传来的请求，调用领域对象的验证方法，通过仓库接口持久化领域对象，并触发事件通知其他系统。

调度器（`Scheduler`）作为特殊的领域服务，负责从数据库中扫描待发送的通知，根据发送策略分配到不同的执行队列。`service/scheduler` 的存在体现了DDD中**领域服务**的概念：当业务逻辑跨越多个聚合根，或需要协调多个领域对象时，就需要领域服务来承担这种协调职责。

Sources: [scheduler.go](internal/service/scheduler/scheduler.go), [notification.go](internal/service/notification/notification.go)

## 上下文映射与限界上下文

通知平台在设计上体现了**限界上下文**的划分思想，虽然作为单一系统部署，但在领域模型层面进行了明确的职责划分。核心上下文包括：通知发送上下文、供应商管理上下文、模板管理上下文、配额控制上下文和回调处理上下文。

每个上下文拥有自己的领域模型和仓储接口，通过**共享内核**模式共享通用的值对象（如 `Channel`、`SendStatus`）。这种设计避免了上下文之间的过度耦合，同时保持了关键的领域概念一致性。以模板上下文为例，`ChannelTemplate` 聚合根管理模板的核心属性及其版本集合，与通知聚合根通过 `TemplateID` 和 `VersionID` 进行关联，而非直接引用聚合根对象，这种设计减少了聚合之间的耦合度。

Sources: [template.go](internal/domain/template.go#L74-L114)

### 领域事件的解耦机制

事件驱动是领域间解耦的关键机制。平台的 `internal/event` 目录组织了不同领域的事件处理器：审计事件、故障切换事件、通知事件、限流事件和模板事件。领域对象在状态变更时发布事件，其他领域订阅事件并做出响应，这种**发布-订阅**模式实现了领域间的松耦合。

以容灾切换为例，当某个供应商发生故障时，`failover` 事件处理器监听故障事件，触发供应商的切换逻辑，而无需在供应商领域内部耦合故障切换的具体实现。这种设计使得每个领域可以专注于自身的核心职责，跨领域的协调由事件机制完成。

Sources: [failover](internal/event/failover), [notification](internal/event/notification)

## 资源库与数据访问策略

资源库的设计遵循**集合隐喻**：它向上层提供的接口类似于内存中的集合操作，隐藏了底层的数据库访问细节。以 `NotificationRepository` 为例，它提供 `Create`、`FindByID`、`FindByStatus` 等方法，调用方如同操作集合一样操作领域对象，而资源库内部实现复杂的数据库访问逻辑。

平台采用**分层存储策略**：DAO 层负责直接的数据库操作，Cache 层提供读写缓存，DAO 支持分库分表策略（`dao/sharding`）。这种分层保证了查询性能与数据一致性的平衡。缓存层分别实现了本地缓存（`cache/local`）和分布式缓存（`cache/redis`），针对不同的访问模式选择合适的缓存策略。

Sources: [notification.go](internal/repository/notification.go), [dao](internal/repository/dao)

### 配额控制的领域建模

配额管理作为独立的领域概念，通过 `Quota` 领域对象和 `BusinessConfig` 中的 `QuotaConfig` 进行表达。配额控制并非简单的技术限制，而是体现业务合同和服务等级的领域约束。月度配额配置针对不同渠道（短信、邮件）设置独立的限制值，这种设计体现了**业务语义的精确建模**。

配额领域服务（`service/quota`）负责配额的扣减、查询和重置逻辑。月度重置的定时任务（`QuotaMonthlyResetCron`）体现了领域逻辑与调度基础设施的协作：领域服务定义"重置配额"的业务意图，调度器负责在合适的时间触发这个意图。

Sources: [quota.go](internal/domain/quota.go#L1-L8), [config.go](internal/domain/config.go#L13-L50), [quota.go](internal/service/quota/quota.go)

## 架构决策的哲学基础

平台采用DDD架构的根本动机在于**管理复杂度**。通知发送看似简单的业务场景，实际上涉及大量的领域规则：多渠道适配、多供应商选择、配额管理、模板渲染、发送策略、容灾切换、限流熔断、幂等控制、审计合规等。如果采用事务脚本或贫血模型，这些规则将散落在各处，难以维护和演进。

DDD通过**统一语言**、**聚合设计**、**限界上下文**和**分层架构**等手段，使业务规则在代码中得到显式表达，领域知识沉淀在领域模型中，而非隐含在数据库表结构或业务流程图中。这种设计使新成员能够通过阅读代码快速理解业务全貌，也为后续的功能扩展和架构重构奠定了坚实基础。

**领域模型的持续演进**是DDD架构的核心价值。当业务规则变化时，开发者只需定位到对应的领域对象或领域服务，修改方法实现，而无需担心影响其他功能。这种局部性保证了系统的可维护性，也使得单元测试能够针对领域逻辑进行高覆盖率的验证。

Sources: [errs](internal/errs/error.go), [ioc](internal/ioc/app.go)

## 架构演进的下一步

理解DDD架构后，建议按照以下顺序深入学习核心技术实现：

1. **[gRPC API设计与生成](6-grpc-apishe-ji-yu-sheng-cheng)**：了解接口层如何通过协议定义实现前后端解耦
2. **[通知发送领域](7-tong-zhi-fa-song-ling-yu)**：深入理解核心聚合根的业务规则和状态机设计
3. **[渠道与供应商管理](8-qu-dao-yu-gong-ying-shang-guan-li)**：学习多渠道适配和供应商选择策略的领域设计
4. **[事件驱动架构](12-shi-jian-qu-dong-jia-gou)**：掌握领域事件的发布订阅机制和领域间协调模式

这种从架构思想到技术实现的递进学习路径，能够帮助开发者建立完整的DDD实践认知体系。