通知平台的定时任务与调度器系统基于依赖注入框架构建，采用分层设计实现任务编排与执行。该系统通过 Ego 框架的 ecron 组件提供 cron 定时调度能力，结合 loopjob 包实现周期性任务管理，为配额重置、缓存刷新、通知调度等核心业务提供可靠的定时触发机制。

## 架构设计概览

定时任务系统分为两个维度：基于时间表达式的 cron 任务和基于轮询机制的 loopjob 任务。cron 任务适用于固定时间触发的业务逻辑，如每月配额重置、周期性缓存刷新；loopjob 任务适用于持续轮询处理队列数据的场景，如通知调度、回调处理等。系统通过依赖注入容器管理所有任务实例，确保任务间的解耦和可测试性。

```mermaid
flowchart TB
    subgraph InitLayer[初始化层]
        IOC[IOC容器]
    end
    
    subgraph CronLayer[Cron任务层]
        Cron[ecron调度器]
        QuotaReset[MonthlyResetCron<br/>每月配额重置]
        CacheRefresh[BusinessConfigRepository<br/>业务配置缓存刷新]
    end
    
    subgraph TaskLayer[LoopJob任务层]
        TaskRunner[Task运行器]
        CallbackTask[AsyncRequestResultCallbackTask<br/>异步回调结果处理]
        Scheduler[NotificationScheduler<br/>通知调度器]
        TimeoutTask[SendingTimeoutTask<br/>发送超时处理]
        TxCheckTask[TxCheckTask<br/>事务检查任务]
    end
    
    subgraph Infrastructure[基础设施层]
        LoopJob[loopjob包]
        Sharding[shardingloopjob<br/>分片轮询]
        Resource[resource管理]
    end
    
    IOC --> Cron
    IOC --> TaskRunner
    
    Cron --> QuotaReset
    Cron --> CacheRefresh
    
    TaskRunner --> CallbackTask
    TaskRunner --> Scheduler
    TaskRunner --> TimeoutTask
    TaskRunner --> TxCheckTask
    
    CallbackTask -.-> LoopJob
    Scheduler -.-> Sharding
    TimeoutTask -.-> LoopJob
    TxCheckTask -.-> LoopJob
    
    LoopJob --> Sharding
    LoopJob --> Resource
```

Sources: [cron.go](internal/ioc/cron.go#L1-L14), [task.go](internal/ioc/task.go#L1-L21)

## Cron 定时任务系统

### 配置加载与任务注册

系统通过 `Crons` 函数注册所有 cron 任务，该函数接收已注入的任务实例并返回 ecron 任务列表。每个 cron 任务的配置通过 Ego 框架的配置文件进行管理，使用 `ecron.Load` 方法从配置中心加载 cron 表达式和相关参数。任务注册采用函数式选项模式，通过 `ecron.WithJob` 将具体业务逻辑绑定到调度器。

当前系统注册两个核心 cron 任务：`quotaMonthlyReset` 负责每月执行配额数据重置，确保用户额度周期性刷新；`loadBusinessLocalCache` 定期从数据库加载业务配置到本地缓存，减少数据库访问压力。这种设计将业务逻辑与调度配置分离，便于运维人员动态调整任务执行时间而无需重新部署服务。

Sources: [cron.go](internal/ioc/cron.go#L8-L13)

### 配额重置任务实现

配额重置任务由 `MonthlyResetCron` 服务实现，其核心方法 `Do` 作为 cron job 的执行入口。该任务通过事务方式处理配额重置逻辑，确保数据一致性。任务执行时机遵循 cron 表达式配置，典型配置为每月 1 日凌晨执行，避免对业务高峰期产生影响。

Sources: [cron.go](internal/ioc/cron.go#L9), [task.go](internal/ioc/task.go#L10-L19)

## LoopJob 任务调度系统

### 任务注册与统一管理

LoopJob 系统通过 `InitTasks` 函数统一注册所有周期性轮询任务，返回 `Task` 接口切片供主程序启动。该设计将不同类型的后台任务抽象为统一接口，主程序无需关心具体实现细节，只需调用 `Start` 方法即可启动所有任务。当前注册四类核心任务：异步回调结果处理任务、通知调度器、发送超时处理任务以及事务检查任务，涵盖通知生命周期中的各关键阶段。

Sources: [task.go](internal/ioc/task.go#L11-L19)

### LoopJob 基础框架

loopjob 包提供周期性任务执行的基础设施，核心是 `LoopJob` 结构体，封装了任务执行间隔、停止信号、并发控制等通用逻辑。该框架支持优雅停机，当接收到终止信号时能够完成当前正在执行的任务后再退出，避免数据中断。`Resource` 组件管理任务执行过程中的资源依赖，提供资源获取、释放的标准化流程。

| 组件类型 | 职责描述 | 使用场景 |
|---------|---------|---------|
| LoopJob | 基础轮询任务框架 | 单实例任务的周期执行 |
| ShardingLoopJob | 分片轮询任务框架 | 分布式分片任务调度 |
| Resource | 资源生命周期管理 | 数据库连接、锁资源管理 |

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L1), [resource.go](internal/pkg/loopjob/resource.go#L1)

### 通知调度器核心逻辑

通知调度器作为 LoopJob 任务的核心实现，负责从待发送队列中提取通知任务并分发给相应的渠道供应商。调度器支持普通模式和分片模式，分片模式通过 `ShardingLoopJob` 实现，允许多个服务实例协同处理队列数据，每个实例只处理特定分片的数据，避免重复消费。调度器通过 hash 算法将通知任务分配到不同分片，实现负载均衡和水平扩展能力，详细分片策略参见[分片调度策略](17-fen-pian-diao-du-ce-lue)。

Sources: [scheduler.go](internal/service/scheduler/scheduler.go#L1), [sharding_scheduler.go](internal/service/scheduler/sharding_scheduler.go#L1)

### 异步回调结果处理任务

异步回调结果处理任务负责处理供应商返回的异步通知结果。该任务周期性扫描回调日志表，提取未处理的回调记录，解析回调数据并更新通知发送状态。任务通过重试机制处理临时失败，确保回调结果最终一致性。该任务与回调日志写入流程解耦，避免同步等待供应商回调影响主流程性能。

Sources: [task.go](internal/ioc/task.go#L12)

### 发送超时处理任务

发送超时处理任务监控通知发送的生命周期，识别超过预期时间仍未收到最终状态的 notification 记录。该任务定期扫描发送中的通知，对比当前时间与发送开始时间，对超时记录标记为失败状态并触发错误处理流程。超时阈值的配置参见[通知发送领域](7-tong-zhi-fa-song-ling-yu)中的发送策略配置。

Sources: [task.go](internal/ioc/task.go#L14)

### 事务检查任务

事务检查任务处理分布式事务中的异常情况，确保通知发送的最终一致性。该任务定期扫描事务状态表，检查处于中间状态的事务记录，通过幂等性机制重新触发通知发送或执行回滚操作。该机制与[幂等性设计](16-mi-deng-xing-she-ji)紧密配合，保证消息不丢失、不重复。

Sources: [task.go](internal/ioc/task.go#L15)

## 任务生命周期管理

### 启动与优雅停机

定时任务的启动在应用初始化阶段完成，主程序通过 IOC 容器获取所有任务实例，依次调用 `Start` 方法启动后台线程。优雅停机机制通过 context 和 channel 实现，当应用程序收到 SIGTERM 或 SIGINT 信号时，主程序取消 context，各个任务监听到取消信号后停止接收新任务并等待当前任务执行完成，最终安全退出。

```mermaid
sequenceDiagram
    participant Main as 主程序
    participant IOC as IOC容器
    participant Cron as Cron调度器
    participant Task as Task运行器
    participant LoopJob as LoopJob实例
    
    Main->>IOC: 初始化依赖注入
    IOC->>Cron: 注册cron任务
    IOC->>Task: 注册LoopJob任务
    
    Main->>Cron: Start()
    activate Cron
    Cron->>Cron: 启动定时调度
    
    Main->>Task: Start()
    activate Task
    Task->>LoopJob: 启动goroutine
    activate LoopJob
    LoopJob->>LoopJob: 开始轮询执行
    
    Note over Main: 收到终止信号
    
    Main->>Cron: Stop()
    Cron->>Cron: 等待当前任务完成
    deactivate Cron
    
    Main->>Task: Stop()
    Task->>LoopJob: 发送停止信号
    LoopJob->>LoopJob: 完成当前任务后退出
    deactivate LoopJob
    deactivate Task
    
    Main->>Main: 应用退出
```

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L1), [app.go](internal/ioc/app.go#L1)

## 配置与调优

### Cron 任务配置示例

Cron 任务通过配置文件管理调度时间表达式，典型配置如下：

```yaml
cron:
  quotaMonthlyReset:
    spec: "0 0 0 1 * ?"  # 每月1日0点执行
    immediateRun: false   # 启动时不立即执行
  loadBusinessLocalCache:
    spec: "0 */5 * * * ?"  # 每5分钟执行一次
    immediateRun: true     # 启动时立即执行一次
```

配置项说明表：

| 配置项 | 类型 | 说明 | 示例值 |
|--------|------|------|--------|
| spec | string | Cron表达式，支持秒级精度 | `"0 */5 * * * ?"` |
| immediateRun | bool | 应用启动时是否立即执行一次 | `true` |
| enable | bool | 是否启用该任务 | `true` |

Sources: [cron.go](internal/ioc/cron.go#L9-L10)

### LoopJob 任务参数调整

LoopJob 任务的执行间隔需要根据业务量和系统负载进行调整。通知调度器建议间隔设置为秒级（如 500ms-2s），确保通知及时发送；回调处理任务间隔可设置为 1-5 秒，平衡实时性与数据库压力；超时检查和事务检查任务间隔可设置为分钟级（如 1-5 分钟），因为这两个任务处理的是异常情况，对实时性要求相对较低。

生产环境中建议通过监控系统观察任务执行耗时和队列积压情况，动态调整执行间隔。若发现队列持续积压，应考虑缩小执行间隔或增加服务实例数量；若 CPU 或数据库负载过高，可适当增大执行间隔或优化批量处理逻辑。

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L1)

## 监控与可观测性

定时任务系统的可观测性通过 Prometheus 指标和分布式链路追踪实现。每个任务执行过程中记录执行次数、耗时分布、错误率等指标，通过 `[Prometheus监控指标](21-prometheusjian-kong-zhi-biao)` 章节介绍的Exporter暴露。分布式链路追踪记录单次任务执行的完整调用链，包括数据库查询、缓存访问、外部API调用等，帮助定位性能瓶颈和错误根因。

关键监控指标包括：任务执行成功率、平均执行耗时、队列积压长度、cron任务执行延迟等。建议配置告警规则，当任务失败率超过阈值或队列积压长度持续增长时触发告警，确保及时发现和处理异常。

Sources: [loopjob.go](internal/pkg/loopjob/loopjob.go#L1)

## 扩展阅读

- **[分片调度策略](17-fen-pian-diao-du-ce-lue)**: 深入理解 ShardingLoopJob 的分片算法和分布式协调机制
- **[幂等性设计](16-mi-deng-xing-she-ji)**: 事务检查任务如何保证消息最终一致性
- **[通知发送领域](7-tong-zhi-fa-song-ling-yu)**: 了解通知调度器处理的核心业务逻辑
- **[Prometheus监控指标](21-prometheusjian-kong-zhi-biao)**: 定时任务监控指标的定义和使用
- **[依赖注入与组件管理](23-yi-lai-zhu-ru-yu-zu-jian-guan-li)**: IOC容器如何管理任务依赖关系