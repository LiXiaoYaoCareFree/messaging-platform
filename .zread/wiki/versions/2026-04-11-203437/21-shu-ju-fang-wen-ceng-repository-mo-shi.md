数据访问层是领域驱动设计（DDD）中的基础设施层核心组件，负责将领域对象的持久化操作与业务逻辑解耦。本平台通过 **Repository 模式**构建了清晰的数据访问抽象，实现了数据库操作、缓存策略与业务逻辑的分离，为上层服务提供统一、简洁的数据访问接口。

Sources: [repository directory structure](internal/repository/)

## 架构设计：三层分离策略

Repository 模式在本平台采用了分层设计思想：**Repository 层**面向领域模型提供聚合根级别的数据操作接口，**DAO（Data Access Object）层**封装具体的数据库操作细节，**Cache 层**独立管理缓存逻辑。这种设计使数据访问职责清晰分离，便于独立演进和测试。

```mermaid
graph TB
    Service[服务层 Service]
    Repository[Repository 层<br/>聚合根数据访问]
    DAO[DAO 层<br/>数据库操作封装]
    Cache[Cache 层<br/>缓存管理]
    DB[(数据库 MySQL)]
    Redis[(Redis 缓存)]
    
    Service -->|操作领域对象| Repository
    Repository -->|委托数据持久化| DAO
    Repository -->|委托缓存管理| Cache
    DAO -->|SQL 操作| DB
    Cache -->|缓存读写| Redis
    
    style Repository fill:#e1f5fe
    style DAO fill:#f3e5f5
    style Cache fill:#fff3e0
```

Sources: [repository structure](internal/repository/), [domain models](internal/domain/)

## Repository 层：聚合根数据访问

Repository 层是业务逻辑与数据存储的直接边界，每个 Repository 负责一个聚合根的完整生命周期管理。平台定义了多个 Repository 实现以支撑核心业务场景：`NotificationRepository` 管理通知记录的持久化，`ProviderRepository` 处理渠道提供商配置，`QuotaRepository` 负责配额数据的读写，`TemplateRepository` 封装模板管理逻辑，`ConfigRepository` 管理系统配置，`TxNotificationRepository` 实现事务通知的特殊存储需求，`CallbackLogRepository` 记录回调日志数据。

这种按聚合根划分的设计确保了每个 Repository 的职责单一性，避免了"上帝对象"（God Object）的反模式。Repository 接口通常定义在领域层（domain），实现在基础设施层（repository），这种依赖倒置使业务逻辑不依赖具体存储实现。

Sources: [notification repository](internal/repository/notification.go), [provider repository](internal/repository/provider.go), [quota repository](internal/repository/quota.go)

## DAO 层：数据库操作封装

DAO（Data Access Object）层是 Repository 层的协作对象，封装了原生 SQL 操作和复杂查询逻辑。平台在 `dao/` 子目录下组织了所有数据库访问代码，包括：`notification.go` 封装通知表的基础 CRUD 操作，`provider.go` 实现提供商配置的数据库操作，`quota.go` 处理配额数据表访问，`template.go` 管理模板数据持久化，`config.go` 封装配置表的数据库操作，`callback_log.go` 记录回调日志的数据库写入。

特别值得注意的是 **分库分表支持**：`dao/sharding/` 子目录包含了针对分片数据表的特殊 DAO 实现。`sharding/notification.go` 处理分片后的通知表数据访问，`sharding/notification_task.go` 管理分片任务表，`sharding/tx_notification.go` 和 `sharding/txn_task.go` 分别处理事务通知的分片操作。这种将分片逻辑封装在 DAO 层的做法，使得上层 Repository 无需感知分片细节，保持接口简洁。

Sources: [dao directory](internal/repository/dao/), [sharding dao](internal/repository/dao/sharding/)

## Cache 层：多级缓存策略

缓存是高性能系统的关键组件，平台设计了独立的 `cache/` 子目录管理缓存逻辑。缓存层采用了 **多级缓存架构**，包括本地缓存和分布式缓存两种实现：`cache/local/` 目录实现进程内本地缓存，适合高频访问、变更较少的配置数据；`cache/redis/` 目录实现基于 Redis 的分布式缓存，支持集群共享和数据一致性。

缓存层与 Repository 的协作模式是典型的 **Read-Through/Write-Through 策略**：Repository 读取数据时优先访问缓存，缓存未命中再穿透到数据库并回填缓存；写入数据时同时更新缓存和数据库。这种设计在 `config.go` 和 `quota.go` 中有明确体现：配置数据和配额数据都具有高读低写的特性，非常适合缓存优化。

Redis 缓存层还引入了 **Lua 脚本支持**（`cache/redis/lua/`），用于实现原子性的复杂缓存操作，避免多次网络往返带来的性能损耗。

Sources: [cache directory](internal/repository/cache/), [local cache](internal/repository/cache/local/), [redis cache](internal/repository/cache/redis/)

## 核心实现示例

### NotificationRepository：通知记录管理

`NotificationRepository` 是最复杂的 Repository 之一，管理通知记录的全生命周期。其职责包括：创建新通知记录并持久化到数据库，按条件查询通知列表支持分页和过滤，更新通知状态（待发送 → 发送中 → 成功/失败），记录发送结果和失败原因，支持通知记录的归档和清理。

该 Repository 内部协调多个协作对象：DAO 层的 `NotificationDAO` 执行数据库操作，缓存层提供热点数据的快速访问（如果配置），可能还涉及分片路由逻辑（如果启用了分库分表）。上层的 `Scheduler` 或 `Sender` 服务通过调用 Repository 的方法即可完成数据操作，无需关心底层的 SQL 构造、缓存失效、分片路由等复杂逻辑。

Sources: [notification repository](internal/repository/notification.go), [notification dao](internal/repository/dao/notification.go)

### QuotaRepository：配额数据管理

`QuotaRepository` 演示了 Repository 模式在资源控制场景的应用。配额数据具有读多写多、需要原子性操作的特点，因此该 Repository 特别注重并发安全和性能：配额扣减操作必须是原子的，需要使用 Redis INCR 或 MySQL 乐观锁；配额查询频繁，需要缓存加速；配额重置操作需要分布式锁保护，避免并发冲突。

平台上存在两个版本的配额 Repository 实现：`quota.go` 是原始实现，`quota_v2.go` 是优化版本（可能引入了更好的缓存策略或并发控制）。这种版本并存体现了 Repository 模式的另一个优势：**实现可替换性**，在不改变接口的前提下可以演进优化实现细节。

Sources: [quota repository](internal/repository/quota.go), [quota v2](internal/repository/quota_v2.go), [quota cache](internal/repository/cache/quota.go)

### TxNotificationRepository：事务通知专用存储

`TxNotificationRepository` 针对 **事务通知**场景的特殊需求设计。事务通知涉及预发送、确认、回查等复杂状态转换，需要特殊的数据存储格式：预发送时记录半消息，确认时修改消息状态，回查时查询历史记录，超时处理需要清理过期数据。

该 Repository 与 `TxNotificationDAO` 协作，可能还用到 `dao/sharding/tx_notification.go` 的分片支持。事务通知的可靠性要求高，因此该 Repository 特别注重数据一致性和幂等性保证。

Sources: [tx notification repository](internal/repository/tx_notification.go), [tx notification dao](internal/repository/dao/tx_notification.go)

## Repository 与领域模型的关系

Repository 模式的核心价值在于 **为领域模型提供数据访问抽象**。领域层（`internal/domain/`）定义了核心实体和值对象：`domain/notification.go` 定义通知聚合根，`domain/provider.go` 定义渠道提供商实体，`domain/quota.go` 定义配额实体，`domain/template.go` 定义模板实体，`domain/config.go` 定义配置实体。

Repository 接口的签名通常以领域对象为参数和返回值，例如 `Save(notification *domain.Notification)` 或 `FindById(id int64) (*domain.Notification, error)`。这种设计使业务逻辑层完全基于领域对象编程，存储细节被 Repository 实现隐藏。当存储方案从 MySQL 切换到 PostgreSQL 或 MongoDB 时，只需修改 Repository 实现，业务代码无需变动。

Sources: [domain models](internal/domain/), [notification domain](internal/domain/notification.go), [provider domain](internal/domain/provider.go)

## 设计模式与最佳实践

平台在 Repository 实现中体现了多项最佳实践：**依赖倒置原则**使 Repository 接口属于领域层，实现在基础设施层，业务逻辑依赖抽象而非具体实现；**单一职责原则**确保每个 Repository 只管理一个聚合根，避免职责混淆；**封装原则**要求 Repository 隐藏所有数据访问细节，上层只感知业务方法；**可测试性**通过接口抽象使 Repository 可以轻松 Mock，支持单元测试。

Repository 层也遵循了 **限界上下文** 的设计理念：不同业务模块（notification、provider、template、config）各自独立的 Repository，避免了跨上下文的数据耦合。当系统需要演进为微服务架构时，每个 Repository 及其相关的 DAO、Cache 可以独立部署为数据访问服务。

Sources: [repository pattern](internal/repository/), [domain driven design](internal/domain/)

## 与其他层的协作关系

Repository 层在分层架构中处于承上启下的关键位置：**服务层的下游依赖**是 Repository，服务通过 Repository 操作领域对象，完成业务逻辑；**领域模型的数据管家**是 Repository，领域对象的持久化由 Repository 完成；**基础设施层的组织者**是 Repository，DAO、Cache、分片路由等基础设施组件由 Repository 协调；**数据库访问的抽象者**是 Repository，SQL 构造、事务管理由 Repository 封装，上层无需感知。

这种清晰的分层设计使得系统具备良好的可维护性和可扩展性。当需要引入新的存储技术（如时序数据库记录监控数据）时，只需新增相应的 DAO 和 Repository 实现即可，现有代码不受影响。

Sources: [layered architecture](internal/), [service layer](internal/service/)

## 延伸阅读

要深入理解本平台的 Repository 模式实践，建议按以下路径学习：[领域模型：核心实体与业务抽象](5-ling-yu-mo-xing-he-xin-shi-ti-yu-ye-wu-chou-xiang) 详细介绍了 Repository 操作的领域对象定义；[分库分表实践：设计与实现](22-fen-ku-fen-biao-shi-jian-she-ji-yu-shi-xian) 深入解析 DAO 层的分库分表实现细节；[缓存策略：多级缓存与一致性](18-huan-cun-ce-lue-duo-ji-huan-cun-yu-zhi-xing) 探讨 Repository 中的缓存应用模式；[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi) 分析 Repository 层的性能监控实践。