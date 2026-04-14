通知平台的**数据仓库与缓存设计**采用经典的分层架构，通过 Repository 模式隔离领域逻辑与数据访问细节，结合本地缓存与分布式缓存构建多级缓存体系，确保系统在高并发场景下的数据一致性与访问性能。核心设计理念包括：领域模型与持久化模型分离、多级缓存策略、乐观锁并发控制、以及额度扣减的缓存优先策略。

## 架构分层与职责划分

数据访问层遵循清晰的职责分层：**Domain 层**定义业务领域模型（如 Notification、Template 等），**Repository 层**提供面向领域的抽象数据访问接口，**DAO 层**封装具体的数据库操作实现，**Cache 层**则构建多级缓存体系加速数据访问。这种分层设计使得领域层完全独立于底层存储技术，便于测试与技术演进。

```mermaid
graph TB
    subgraph Domain Layer
        DM[Domain Models<br/>Notification/Template]
    end
    
    subgraph Repository Layer
        RI[Repository Interface<br/>NotificationRepository]
        RC[Repository Cache<br/>QuotaCache]
    end
    
    subgraph DAO Layer
        DI[DAO Interface<br/>NotificationDAO]
        DE[DAO Entity<br/>GORM Models]
    end
    
    subgraph Cache Layer
        LC[Local Cache<br/>go-cache]
        RC2[Redis Cache<br/>Lua Scripts]
    end
    
    subgraph Storage Layer
        DB[(MySQL<br/>Sharding)]
    end
    
    DM --> RI
    RI --> RC
    RI --> DI
    DI --> DE
    DE --> DB
    RC --> LC
    RC --> RC2
    RC2 --> DB
```

**Repository 接口设计**体现了领域驱动思想，方法命名直接反映业务语义而非数据库操作。以 `NotificationRepository` 为例，`Create`、`CreateWithCallbackLog`、`BatchCreate` 等方法直接对应业务场景，内部则协调 DAO 操作、缓存更新、额度扣减等多个数据访问步骤。Repository 层还负责领域对象与持久化对象之间的双向转换，通过 `toEntity` 和 `toDomain` 方法完成模型映射。

Sources: [notification.go](internal/repository/notification.go#L1-L34), [domain notification](internal/domain/notification.go#L1-L100)

## Repository 模式实现

**通知仓储实现**展示了典型的 Repository 模式应用。`notificationRepository` 结构体持有 DAO 接口和 Quota 缓存接口，通过依赖注入获取具体实现。创建通知时采用**缓存优先扣减额度**策略：先调用 `quotaCache.Decr` 扣减 Redis 中的额度，再执行数据库插入，若插入失败则通过 `quotaCache.Incr` 归还额度。这种设计将额度控制的性能压力转移到缓存层，避免数据库成为瓶颈。

**模型转换逻辑**封装在 `toEntity` 和 `toDomain` 方法中。`toEntity` 将领域对象转换为 DAO 层的数据库实体，处理复杂字段的序列化（如 `Receivers` 和 `TemplateParams` 的 JSON 序列化）；`toDomain` 则负责反序列化及类型转换（如时间戳转 `time.Time`，字符串转枚举类型）。这种双向转换确保领域层与持久化层的解耦。

**批量操作优化**体现在 `BatchCreate` 和 `BatchCreateWithCallbackLog` 方法中。通过 `slice.Map` 提前完成模型转换，再调用 DAO 的批量插入方法，减少数据库往返次数。额度扣减也相应采用 `mutiDecr` 批量操作，失败时通过 `mutiIncr` 批量归还，保证原子性语义。

Sources: [notification repository](internal/repository/notification.go#L35-L200)

## DAO 层数据访问

**DAO 接口抽象**定义了数据访问的完整契约。`NotificationDAO` 接口包含单条与批量操作、查询与更新、状态变更等各类方法。接口设计遵循最小知识原则：Repository 层只需知道接口方法签名，无需关心底层实现细节（如是否使用分库分表、是否采用读写分离等）。

**数据库实体定义**使用 GORM 标签声明表结构与索引策略。`Notification` 实体包含唯一索引 `idx_biz_id_key`（保证业务内幂等性）、复合索引 `idx_biz_id_status`（加速按业务与状态查询）、时间窗索引 `idx_scheduled`（优化定时任务调度查询）。`Version` 字段配合 CAS 操作实现乐观锁，防止并发更新冲突。

**事务管理**通过 `db.Transaction` 方法实现，确保通知创建与回调日志插入的原子性。`createV1` 方法展示了如何在同一事务中完成通知插入与额度扣减（直接操作 Quota 表），但当前实现采用了缓存优先策略，事务中仅包含通知与回调日志的创建。`isUniqueConstraintError` 方法通过解析 MySQL 错误码（1062）识别唯一索引冲突，将其转换为领域语义的错误类型 `ErrNotificationDuplicate`。

Sources: [notification dao](internal/repository/dao/notification.go#L1-L200)

## 多级缓存架构

**缓存层组织**体现了本地缓存与分布式缓存的协作关系。`cache/local` 目录实现基于 `go-cache` 的进程内缓存，适用于高频访问且变更较少的配置数据；`cache/redis` 目录实现基于 Redis 的分布式缓存，通过 Lua 脚本保证原子性操作。`QuotaCache` 接口定义了额度管理所需的 `Incr`、`Decr` 等方法，具体实现可在本地缓存或 Redis 缓存间切换。

**额度缓存设计**是通知平台的核心特性。通知创建前先扣减 Redis 中的额度，避免数据库层面的额度校验成为性能瓶颈。扣减操作通过 Lua 脚本保证原子性：先检查剩余额度，再执行扣减，最后返回扣减结果。若通知创建失败，Repository 层调用 `Incr` 归还额度，这种**补偿机制**确保额度数据的最终一致性。

**缓存更新策略**采用 Cache-Aside 模式：读操作先查缓存，未命中则查数据库并回填缓存；写操作先更新数据库，再删除缓存。Repository 层在创建通知后不主动更新缓存，而是依赖查询时的懒加载机制。这种策略适合写多读少的场景，避免无效的缓存更新开销。

Sources: [cache directory](internal/repository/cache), [quota cache](internal/repository/cache/quota.go#L1-L30)

## 数据库连接与初始化

**连接管理**通过 IoC 容器集中配置。`InitDB` 函数加载配置、创建连接、初始化表结构、注册插件，最后返回 GORM 组件。`WaitForDBSetup` 方法实现数据库就绪等待，通过指数退避重试策略（初始间隔 1 秒，最大间隔 10 秒，最多重试 10 次）应对容器启动时序问题，这是微服务环境下的常见实践。

**插件扩展机制**体现了可观测性设计。`tracing.NewGormTracingPlugin` 注入分布式链路追踪，记录 SQL 执行上下文（如 Span ID、Trace ID）；`metrics.NewGormMetricsPlugin` 收集数据库性能指标（如查询延迟、连接池状态）。这些插件通过 GORM 的 `Use` 方法注册，对所有数据库操作透明生效。

**表结构初始化**通过 `dao.InitTables` 完成，使用 GORM 的 AutoMigrate 能力根据实体定义自动创建或更新表结构。这种模式简化了开发环境的数据库准备，但在生产环境建议使用独立的数据库迁移工具（如 Flyway、Liquibase）进行版本化管理。

Sources: [db ioc](internal/ioc/db.go#L1-L67)

## 分库分表支持

**分片策略实现**位于 `dao/sharding` 目录。`notification.go`、`notification_task.go` 等文件处理分库分表场景下的数据访问逻辑。分片键通常选择 `BizID`，同一业务的通知数据路由到相同的数据库分片，确保业务内的查询效率。分片调度器在 `ioc/sharding_scheduler.go` 中初始化，根据配置创建分片连接池。

**分片查询优化**需要考虑跨分片聚合与排序的问题。`FindReadyNotifications` 方法在分库分表场景下可能需要并发查询多个分片，再在应用层合并结果。这种设计牺牲了一定的查询性能，换取写入能力的线性扩展。定时调度器会根据分片策略批量拉取待发送通知，减少跨分片查询的频率。

Sources: [sharding dao](internal/repository/dao/sharding), [sharding scheduler](internal/ioc/sharding_scheduler.go#L1-L30)

## 并发控制与幂等性

**乐观锁实现**通过 `Version` 字段配合 CAS 操作完成。`CASStatus` 方法构造 SQL：`UPDATE notifications SET status = ?, version = version + 1 WHERE id = ? AND version = ?`，利用数据库的原子更新特性防止并发修改冲突。若更新影响行数为 0，说明版本已变更，业务层需重新查询最新状态后重试。

**幂等性保障**依赖唯一索引 `idx_biz_id_key`。通知创建时，`BizID` 与 `Key` 的组合确保同一业务内的通知唯一性。若发生重复创建，数据库返回唯一索引冲突错误（错误码 1062），DAO 层捕获后转换为 `ErrNotificationDuplicate` 错误，Repository 层可据此实现幂等语义（如返回已有记录而非报错）。

**批量状态更新**方法 `BatchUpdateStatusSucceededOrFailed` 分别处理成功与失败的通知状态变更，每组更新都在单独的事务中执行，避免单个失败导致整批回滚。这种设计在批量发送场景下平衡了原子性与性能的关系。

Sources: [notification dao](internal/repository/dao/notification.go#L200-L350), [notification repository](internal/repository/notification.go#L100-L180)

## 设计权衡与实践建议

**缓存一致性取舍**是本设计的核心权衡点。采用额度缓存的最终一致性模型，通知创建与额度扣减存在短暂不一致窗口。对于额度耗尽场景，可能出现缓存显示无额度但数据库实际有额度的情况，此时需通过补偿机制（如定期同步缓存与数据库额度）修复数据。若业务对额度一致性要求极高，可采用分布式事务或数据库层面的额度约束。

**分库分表与查询性能**存在天然矛盾。跨分片查询需在应用层聚合，面临性能与内存压力。建议将高频查询条件纳入分片键设计（如按 `BizID` + `Status` 组合分片），或引入搜索引擎（如 Elasticsearch）处理复杂查询场景。定时任务查询可预先标记分片范围，避免全分片扫描。

**模型转换开销**在高吞吐场景下可能成为瓶颈。频繁的 JSON 序列化与反序列化消耗 CPU，可考虑使用代码生成工具（如 `json-iterator/go`）优化性能，或将高频字段拆分为独立列（如 `Receiver` 单独存储首个接收者而非 JSON 数组）。这种优化需在查询灵活性与写入性能间取得平衡。

## 延伸阅读

数据仓库与缓存设计是基础设施层的核心组件，建议结合以下主题深入理解：

- **[领域驱动设计架构](5-ling-yu-qu-dong-she-ji-jia-gou)**：理解 Repository 模式在 DDD 中的定位与职责
- **[配额控制机制](10-pei-e-kong-zhi-ji-zhi)**：额度缓存与扣减策略的详细设计
- **[分片调度策略](17-fen-pian-diao-du-ce-lue)**：分库分表场景下的数据路由与任务调度
- **[幂等性设计](16-mi-deng-xing-she-ji)**：唯一索引与 CAS 操作在幂等性保障中的应用
- **[分布式链路追踪](20-fen-bu-shi-lian-lu-zhui-zong)**：GORM 插件如何注入追踪上下文