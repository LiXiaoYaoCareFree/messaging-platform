异步任务编排系统是通知平台的核心基础设施，负责在没有分布式任务调度平台的情况下，实现可靠的任务调度与执行。该系统通过分布式锁机制确保多实例环境下的任务协调，支持简单轮询和分片调度两种模式，为通知发送、回调处理、超时检测等业务场景提供了高可用的异步处理能力。

## 系统架构概览

异步任务编排系统采用**分布式锁协调 + 无限循环执行**的架构模式。系统定义了统一的任务接口，通过依赖注入机制管理任务生命周期，并提供了两种循环执行器：InfiniteLoop 用于简单任务调度，ShardingLoopJob 用于分片任务处理。

```mermaid
graph TB
    subgraph "任务管理层"
        Task[Task接口]
        T1[AsyncRequestResultCallbackTask<br/>异步回调任务]
        T2[NotificationScheduler<br/>通知调度任务]
        T3[SendingTimeoutTask<br/>发送超时任务]
        T4[TxCheckTask<br/>事务检查任务]
    end

    subgraph "循环执行引擎"
        IL[InfiniteLoop<br/>无限循环执行器]
        SL[ShardingLoopJob<br/>分片循环执行器]
    end

    subgraph "协调机制"
        DLock[分布式锁 Client]
        SS[ShardingStrategy<br/>分片策略]
        RS[ResourceSemaphore<br/>资源信号量]
    end

    Task --> T1
    Task --> T2
    Task --> T3
    Task --> T4
    
    T2 --> IL
    T1 --> SL
    T3 --> SL
    
    IL --> DLock
    SL --> DLock
    SL --> SS
    SL --> RS
```

Sources: [task.go](internal/ioc/task.go#L1-L21), [scheduler.go](internal/service/scheduler/scheduler.go#L1-L70), [loopjob.go](internal/pkg/loopjob/loopjob.go#L1-L127), [shardingloopjob.go](internal/pkg/loopjob/shardingloopjob.go#L1-L164)

## 核心任务类型

系统定义了四种异步任务，各司其职保障通知平台的完整业务流程。

| 任务类型 | 职责描述 | 执行模式 | 关键操作 |
|---------|---------|---------|---------|
| **AsyncRequestResultCallbackTask** | 处理异步通知请求的回调结果，更新通知状态 | 分片调度 | 从数据库查询回调记录，更新通知发送结果 |
| **NotificationScheduler** | 调度待发送的通知任务，触发发送流程 | 简单轮询 | 查询就绪通知，批量发送 |
| **SendingTimeoutTask** | 检测发送超时的通知，执行超时处理 | 分片调度 | 扫描超时通知，标记失败状态 |
| **TxCheckTask** | 事务消息检查，确保一致性 | 分片调度 | 验证事务状态，补偿处理 |

任务初始化采用依赖注入方式，由 IOC 容器管理各任务实例，通过 `InitTasks` 函数统一组装任务列表：

```go
func InitTasks(t1 *callback.AsyncRequestResultCallbackTask,
	t2 scheduler.NotificationScheduler,
	t3 *notification.SendingTimeoutTask,
	t4 *notification.TxCheckTask,
) []Task {
	return []Task{t1, t2, t3, t4}
}
```

Sources: [task.go](internal/ioc/task.go#L10-L20)

## InfiniteLoop 执行器

InfiniteLoop 是异步任务编排的基础执行引擎，实现了**分布式锁抢占 → 业务循环执行 → 锁释放**的完整生命周期管理。该执行器适用于单实例或多实例环境下的任务协调，确保同一时刻只有一个实例执行特定任务。

### 工作流程

```mermaid
sequenceDiagram
    participant App as 应用启动
    participant Loop as InfiniteLoop
    participant DLock as 分布式锁
    participant Biz as 业务函数
    
    App->>Loop: Run(ctx)
    loop 无限循环
        Loop->>DLock: NewLock(key)
        DLock-->>Loop: Lock实例
        Loop->>DLock: Lock(ctx)
        alt 获取锁成功
            DLock-->>Loop: 成功
            loop 业务循环
                Loop->>Biz: 执行业务逻辑
                Biz-->>Loop: 返回结果
                Loop->>DLock: Refresh(ctx)
                alt 续约成功
                    DLock-->>Loop: 续约成功
                else 续约失败
                    DLock-->>Loop: 续约失败
                    Loop->>Loop: 退出业务循环
                end
            end
            Loop->>DLock: Unlock(ctx)
        else 获取锁失败
            DLock-->>Loop: 失败
            Loop->>Loop: Sleep(retryInterval)
        end
    end
```

### 核心设计要点

**分布式锁协调机制**：每个 InfiniteLoop 实例需要提供唯一的 key 作为锁标识，通过 dlock.Client 实现跨实例的互斥控制。锁的默认过期时间为 1 分钟，业务循环每 50 秒执行一次锁续约操作，避免业务执行期间锁过期。

**优雅退出机制**：执行器通过 context 的取消信号实现优雅退出。当 ctx 被取消或超时时，业务循环会立即响应并退出。特别注意，在释放锁时使用 `context.Background()` 创建新的 context，避免因原始 context 已取消导致锁无法释放。

**容错与重试策略**：系统在三个关键节点实现了容错处理：锁初始化失败时暂停 retryInterval 后重试；锁抢占失败时记录日志并暂停；业务执行失败时记录错误并继续循环，同时检测 context 状态决定是否退出。

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L12-L127)

## ShardingLoopJob 执行器

ShardingLoopJob 是 InfiniteLoop 的增强版本，专为**分库分表场景下的任务调度**设计。该执行器支持并行处理多个分片，通过资源信号量控制并发度，实现了高效的任务分发与执行。

### 分片调度架构

```mermaid
graph LR
    subgraph "调度循环"
        Start[调度主循环]
        BC[Broadcast广播分片列表]
        RS{资源信号量<br/>Acquire}
        Gen[生成分片锁Key]
        Lock{抢占锁}
        Exec[启动分片协程]
    end

    subgraph "分片执行协程"
        TL[tableLoop]
        BL[bizLoop业务循环]
        Ref[锁续约]
        Unl[释放锁]
        Rel[释放信号量]
    end

    Start --> BC
    BC --> RS
    RS -->|成功| Gen
    RS -->|失败| Start
    Gen --> Lock
    Lock -->|成功| Exec
    Lock -->|失败| Start
    Exec --> TL
    TL --> BL
    BL --> Ref
    Ref --> BL
    Ref -->|失败| Unl
    Unl --> Rel
    Rel --> Start
```

### 关键实现机制

**分片广播机制**：ShardingLoopJob 通过 ShardingStrategy 的 Broadcast 方法获取需要处理的分片列表。对于每个分片，生成格式为 `{baseKey}:{db}:{table}` 的锁标识，确保不同分片任务互不干扰。

**资源信号量控制**：ResourceSemaphore 用于限制实例同时处理的分片数量。在抢占分片锁之前必须先获取信号量，避免单个实例同时处理过多分片导致资源耗尽。处理完成后释放信号量，允许调度其他分片任务。

**并行执行模型**：与 InfiniteLoop 的串行执行不同，ShardingLoopJob 对每个分片启动独立的 goroutine 执行 tableLoop，实现了分片任务的并行处理。每个 tableLoop 独立管理自己的业务循环和锁续约，互不影响。

**Context 传播与分片信息注入**：通过 `sharding.CtxWithDst(ctx, dst)` 将分片信息注入到 context 中，业务函数可以从 context 中提取当前处理的数据库和表信息，实现分片感知的业务逻辑。

Sources: [shardingloopjob.go](internal/pkg/loopjob/shardingloopjob.go#L13-L164)

## 通知调度任务实战

NotificationScheduler 是 InfiniteLoop 的典型应用场景，展示了异步任务编排在通知平台中的实际运用。该任务负责轮询数据库中待发送的通知，并批量触发发送流程。

```go
func (s *staticScheduler) Start(ctx context.Context) {
	const key = "notification_platform_async_scheduler"
	lj := loopjob.NewInfiniteLoop(s.dclient, s.processPendingNotifications, key)
	lj.Run(ctx)
}
```

**业务逻辑实现**：processPendingNotifications 方法实现了核心调度逻辑。首先调用 FindReadyNotifications 查询状态为"就绪"的通知（批量大小默认为 10），然后调用 BatchSend 批量发送。如果没有待发送通知，则休眠 1 秒后重试，避免空轮询浪费资源。

**超时控制**：每次业务执行设置 3 秒超时，确保即时某次业务处理耗时过长，也不会影响锁的续约周期，保障系统的稳定性。

Sources: [scheduler.go](internal/service/scheduler/scheduler.go#L42-L70)

## 技术特性对比

| 特性维度 | InfiniteLoop | ShardingLoopJob |
|---------|-------------|----------------|
| **适用场景** | 单一任务实例调度 | 分库分表场景的多分片并行处理 |
| **并发模型** | 串行执行 | 分片并行执行（协程池） |
| **锁粒度** | 单一全局锁 | 分片级别锁（db:table） |
| **资源控制** | 无限制 | ResourceSemaphore 限制并发度 |
| **Context传播** | 原始context | 注入分片信息的context |
| **实现复杂度** | 简单直观 | 较复杂，需管理多协程生命周期 |
| **扩展性** | 受限于单实例处理能力 | 可随分片数线性扩展 |

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L1-L127), [shardingloopjob.go](internal/pkg/loopjob/shardingloopjob.go#L1-L164)

## 设计模式与最佳实践

### 分布式协调模式

异步任务编排系统采用了**分布式锁 + 无限循环**的组合模式，这种设计在没有独立任务调度平台的场景下具有显著优势。锁的粒度设计遵循"业务隔离"原则：不同任务使用不同的 key 前缀，同类型不同分片使用 `{base}:{db}:{table}` 三段式命名。

### 容错性设计

系统在多个层面实现了容错机制：**锁初始化失败**时记录日志并重试，不影响其他任务执行；**锁抢占失败**时视为正常竞争结果，暂停后重试；**业务执行失败**时仅记录日志，不中断循环继续尝试；**锁续约失败**时主动释放锁并退出业务循环，避免锁过期后仍执行业务导致的并发风险。

### 资源管理最佳实践

合理设置分布式锁的过期时间和续约周期是关键。系统默认锁过期时间为 1 分钟，业务循环 50 秒，续约间隔 3 秒，这种配置既保证了业务有足够执行时间，又避免了锁过期风险。对于分片任务，ResourceSemaphore 的阈值应根据实例资源容量设定，避免过度并发导致资源耗尽。

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L52-L73), [shardingloopjob.go](internal/pkg/loopjob/shardingloopjob.go#L91-L115)

## 与其他系统的协作

异步任务编排系统作为基础设施层，与多个核心系统紧密协作，共同构建完整的通知处理链路。

- **[事件驱动架构](12-shi-jian-qu-dong-jia-gou)**：异步任务的执行结果会触发领域事件，例如通知发送完成触发回调事件，实现后续业务流程的自动流转
- **[分片调度策略](17-fen-pian-diao-du-ce-lue)**：ShardingLoopJob 依赖分片策略确定任务分发范围，实现数据层面的负载均衡
- **[分布式链路追踪](20-fen-bu-shi-lian-lu-zhui-zong)**：任务执行过程通过 context 传播 TraceID，实现跨服务的调用链追踪
- **[容灾切换机制](14-rong-zai-qie-huan-ji-zhi)**：分布式锁的注册中心（etcd）与容灾系统集成，保障在故障场景下的服务连续性