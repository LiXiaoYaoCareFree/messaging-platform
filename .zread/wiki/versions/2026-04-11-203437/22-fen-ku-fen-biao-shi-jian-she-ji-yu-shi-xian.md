本文档深入剖析通知平台中分库分表的核心设计与实现细节。在高并发场景下，单库单表面临性能瓶颈和容量限制，本平台采用了**两层分片架构**——先分库再分表的策略，通过哈希路由算法实现数据的均匀分布，同时保证了查询的高效性和扩展性。

## 分片架构设计

平台采用了**库表两级分片**的设计模式，将数据按照业务维度进行水平切分。核心抽象为 `ShardingStrategy` 结构体，它定义了分库分表的基本规则，包括库前缀、表前缀、分库数量和分表数量四个关键参数。

```mermaid
graph TB
    A[数据写入请求] --> B[ShardingStrategy]
    B --> C{计算哈希值}
    C --> D[Hash bizID + key]
    D --> E[库分片: hashValue % dbSharding]
    E --> F[表分片: hashValue/dbSharding % tableSharding]
    F --> G[定位目标库 DB_x]
    G --> H[定位目标表 Table_y]
    H --> I[写入数据]
    
    J[数据读取请求] --> K{查询类型}
    K -->|通过ID查询| L[ShardWithID<br/>从ID提取哈希]
    K -->|通过业务键查询| M[Shard<br/>计算哈希路由]
    K -->|广播查询| N[Broadcast<br/>遍历所有分片]
    L --> O[定位目标分片]
    M --> O
    N --> P[并发查询所有分片]
```

分片策略核心代码通过 `Shard` 方法实现路由计算。该方法首先调用哈希函数生成 64 位哈希值，然后通过两次取模运算分别计算库索引和表索引，最终返回包含完整库表信息的 `Dst` 结构体。值得注意的是，表分片的计算采用了 `hashValue / dbSharding` 的方式，确保了库间表分布的均匀性。

Sources: [sharding.go](internal/pkg/sharding/sharding.go#L1-L97)

## 哈希路由算法

哈希算法是分库分表的核心，直接影响数据分布的均匀性和查询性能。平台采用了**FNV-1a 算法结合位运算混合**的方案，通过 `Hash(bizID, key)` 函数生成哈希值，确保了极低的碰撞概率和良好的分布特性。

哈希计算过程首先将业务 ID 和业务键组合为字符串，使用 FNV-1a 生成基础哈希值，然后通过 `mixHash` 函数应用位旋转和乘法运算产生雪崩效应，最终通过掩码操作保证结果为非负数。该算法选择了三个具有良好分布特性的质数常量，进一步改善了哈希分布的均匀性。

| 哈希算法特性 | 实现方式 | 优势 |
|------------|---------|-----|
| 基础算法 | FNV-1a 64位 | 快速计算，碰撞率低 |
| 熵值增强 | bizID + key 组合 | 最大化输入熵值 |
| 分布优化 | 位旋转 + 质数乘法 | 雪崩效应，均匀分布 |
| 符号处理 | 掩码清除符号位 | 确保非负结果 |

在路由场景中，平台提供了三种不同的分片定位方式：`Shard(bizID, key)` 用于新数据写入时计算路由目标；`ShardWithID(id)` 用于通过全局唯一 ID 查询时反向定位分片，其中 ID 内部编码了哈希值信息；`Broadcast()` 返回所有可能的分片组合，用于需要跨分片查询的场景。

Sources: [hash.go](internal/pkg/hash/hash.go#L1-L56), [sharding.go](internal/pkg/sharding/sharding.go#L34-L58)

## DAO 层集成实现

分库分表的具体落地在 DAO 层完成，`NotificationShardingDAO` 是实现分片数据访问的核心组件。它维护了一个数据库连接映射表 `dbs`，通过分片策略定位目标数据库和表，然后执行具体的 CRUD 操作。

创建通知时，DAO 首先生成全局唯一 ID，然后计算分片路由，接着在事务中完成通知记录和回调日志的写入。代码中通过 `Transaction` 保证了跨表操作的事务性，同时处理了主键冲突和唯一索引冲突两种异常场景，通过重试机制确保 ID 生成的正确性。

Sources: [notification.go](internal/repository/dao/sharding/notification.go#L1-L150)

## 调度器并发控制

在定时任务调度场景中，平台引入了**资源信号量机制**控制对分库分表的并发访问。`ShardingScheduler` 通过 `ResourceSemaphore` 限制同时锁定的表数量，避免大量并发查询导致数据库压力过大。

调度器采用了自适应批处理策略，根据响应时间和错误率动态调整批次大小。当错误率达到阈值或连续出现错误时，调度器会触发降级逻辑，通过 `BitRing` 环形缓冲区记录错误事件，实现了滑动窗口内的错误率统计。

```mermaid
flowchart LR
    A[ShardingScheduler] --> B[ResourceSemaphore<br/>控制并发表数量]
    B --> C[ShardingLoopJob<br/>遍历所有分片]
    C --> D{获取分布式锁}
    D -->|成功| E[并发查询就绪通知]
    D -->|失败| F[跳过当前分片]
    E --> G[BatchSend<br/>批量发送]
    G --> H[BitRing<br/>记录错误事件]
    H --> I{错误率触发条件?}
    I -->|是| J[触发降级]
    I -->|否| K[调整 batch size]
```

Sources: [sharding_scheduler.go](internal/service/scheduler/sharding_scheduler.go#L1-L113), [sharding_scheduler.go](internal/ioc/sharding_scheduler.go#L1-L94)

## 配置管理与初始化

分库分表相关配置通过 YAML 配置文件管理，在 IOC 层完成组件的初始化和依赖注入。配置项包括分库数量、分表数量、最大锁定表数、批次大小调整参数等，支持运行时动态调整部分参数。

配置初始化流程通过 `InitShardingScheduler` 函数完成，它会从配置中读取参数，创建分片策略实例、资源信号量、批次大小调整器等组件，并启动 etcd 的监听协程响应配置变更。这种设计使得系统能够在不重启服务的情况下动态调整并发控制参数。

Sources: [sharding_scheduler.go](internal/ioc/sharding_scheduler.go#L1-L94)

## 跨分片查询策略

面对需要查询多个分片的场景，平台提供了不同的解决方案。对于通过 ID 列表查询的场景，DAO 首先根据 ID 反向定位分片，将 ID 按分片分组，然后并发查询各个分片，最后合并结果返回。

对于更复杂的跨分片查询，如 `FindReadyNotifications` 方法，采用了**广播遍历**策略。调度器通过 `Broadcast()` 获取所有分片列表，然后对每个分片执行查询，使用分布式锁保证同一时间只有一个实例查询特定分片。这种设计既保证了查询的完整性，又通过分布式协调机制避免了重复查询。

Sources: [notification.go](internal/repository/dao/sharding/notification.go#L120-L150)

## 总结与最佳实践

通知平台的分库分表实现展现了完整的架构设计思路：通过哈希路由实现数据均匀分布、两级分片提供灵活的扩展能力、分布式锁协调并发访问、自适应批次控制实现性能优化。这套方案在高并发、大数据量场景下具备了良好的水平扩展能力和性能表现。

核心设计原则包括：**路由确定性**——相同的业务键总是路由到相同的分片；**扩展平滑性**——新增分库分表时可通过重新哈希实现平滑迁移；**查询优化**——广播查询与分布式协调结合保证查询效率；**并发控制**——资源信号量限制并发访问保护数据库。