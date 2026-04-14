事务消息机制解决了分布式系统中业务操作与消息发送的一致性问题，通过预发送与确认机制确保"本地事务成功则消息必达，本地事务失败则消息不发"的语义保证。本平台实现了完整的事务消息解决方案，采用"半消息+状态确认+回查机制"的三段式设计，有效解决了业务系统与通知平台之间的数据一致性问题。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L1-L66)

## 核心概念与状态模型

事务消息的核心在于"预发送"概念，即在本地事务执行前先创建一条状态为"准备中"的消息记录，待本地事务成功后再确认发送。这种设计本质上是一个**分布式事务协调机制**，通过状态机驱动消息生命周期的各个阶段。平台定义了四种明确的事务状态：

| 状态 | 含义 | 触发时机 | 后续行为 |
|------|------|---------|---------|
| PREPARE | 准备发送 | 业务方调用预发送接口 | 等待Commit或Cancel，或触发回查 |
| COMMIT | 提交 | 业务方本地事务成功后确认 | 消息进入发送队列 |
| CANCEL | 取消 | 业务方主动取消 | 消息标记为已取消，不发送 |
| FAIL | 失败 | 多次回查后仍无法确认 | 消息终止，记录失败原因 |

状态转换遵循单向原则：PREPARE只能转换为COMMIT、CANCEL或FAIL三种终态，不允许逆向转换。这种设计保证了一旦事务消息进入终态，就不会再发生状态漂移，从而避免了分布式系统中的状态不一致问题。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L42-L50)

## 预发送流程设计

预发送是事务消息的第一个关键步骤，它在业务本地事务开始前执行，核心目的是"预留消息资源并锁定发送位置"。具体实现包含三个关键操作：

**第一，创建半消息记录**。系统在事务消息表中插入一条状态为PREPARE的记录，同时在通知表中创建对应的通知实体。这两个操作在数据库层面通过事务保证原子性，要么同时成功要么同时失败，避免了部分写入导致的数据不一致。

**第二，计算初始回查时间**。系统根据业务方配置的事务策略，计算出第一次回查的时间点。计算逻辑考虑了InitialDelay参数（初始延迟秒数），将其转换为毫秒级时间戳并设置到NextCheckTime字段。如果业务方未配置事务策略，则NextCheckTime默认为0，表示不会触发自动回查。

**第三，设置消息状态**。预发送阶段，通知实体的Status被设置为SendStatusPrepare，这是一个中间状态，表示"等待确认"。此状态下消息不会进入发送队列，也不会被调度器处理。

```go
// 预发送核心逻辑
notification.Status = domain.SendStatusPrepare
notification.SetSendTime()
txn := domain.TxNotification{
    Notification: notification,
    Key:          notification.Key,
    BizID:        notification.BizID,
    Status:       domain.TxNotificationStatusPrepare,
}
// 根据配置计算回查时间
if cfg.TxnConfig != nil {
    txn.NextCheckTime = now + int64(cfg.TxnConfig.InitialDelay*1000)
}
return t.repo.Create(ctx, txn)
```

这种设计的优势在于：业务方在执行本地事务前，先在通知平台"占位"成功；即使本地事务失败，通过Cancel操作也能优雅退出；只有本地事务成功后，才通过Commit真正触发发送流程。

Sources: [tx_notification.go](internal/service/notification/tx_notification.go#L73-L92)

## 确认与取消机制

确认和取消是事务消息的两个互补操作，构成了完整的生命周期闭环。Commit操作代表业务方确认"本地事务成功，可以发送消息"，Cancel操作代表业务方声明"本地事务失败或主动放弃，取消消息发送"。

**Commit确认流程**包含三个关键步骤：首先，更新事务消息状态为TxNotificationStatusCommit，同时将关联的通知实体状态更新为SendStatusPending（待发送），这个双重状态更新通过数据库事务保证原子性；其次，根据消息类型判断是否立即发送——如果是立即发送类型，直接调用Sender同步发送消息，避免额外的调度开销；最后，如果是定时消息，Commit后消息会自动进入调度队列，等待定时触发。

**Cancel取消流程**相对简单，直接更新事务消息状态为TxNotificationStatusCancel，同时将通知实体状态更新为SendStatusCanceled。这个操作是幂等的，重复调用不会产生副作用。取消后的消息不会进入发送流程，也不会触发回查机制。

两个操作都通过bizID和key的组合来定位具体的事务消息，这种设计保证了业务方在分布式环境下能够准确操作自己的消息，不会误操作其他业务方的消息。

```go
// Commit核心实现
func (t *txNotificationService) Commit(ctx context.Context, bizID int64, key string) error {
    // 原子更新状态
    err := t.repo.UpdateStatus(ctx, bizID, key, 
        domain.TxNotificationStatusCommit, domain.SendStatusPending)
    if err != nil {
        return err
    }
    // 获取通知详情
    notification, err := t.notiRepo.GetByKey(ctx, bizID, key)
    if err != nil {
        return err
    }
    // 立即发送类型直接发送
    if notification.IsImmediate() {
        _, err = t.sender.Send(ctx, notification)
    }
    return err
}

// Cancel核心实现
func (t *txNotificationService) Cancel(ctx context.Context, bizID int64, key string) error {
    return t.repo.UpdateStatus(ctx, bizID, key, 
        domain.TxNotificationStatusCancel, domain.SendStatusCanceled)
}
```

Sources: [tx_notification.go](internal/service/notification/tx_notification.go#L94-L113)

## 数据持久化层设计

事务消息的可靠性建立在数据持久化层之上，Repository层通过DAO模式将领域模型与数据库操作解耦。TxNotificationRepository接口定义了四个核心方法：

**Create方法**负责创建事务消息记录。它接收领域模型TxNotification，将其转换为DAO层的实体对象，分别构造TxNotification（事务记录）和Notification（通知记录）两个数据库实体，然后调用DAO层的Prepare方法在数据库事务中插入两条记录。这种"双表设计"将事务控制信息与业务通知内容分离，既保证了查询效率，又便于独立扩展。

**UpdateStatus方法**实现状态更新。它根据bizID和key定位记录，同时更新事务消息状态和关联的通知状态。这个方法在Commit和Cancel流程中被调用，通过数据库事务保证两个状态更新的原子性。

**FindCheckBack方法**查询需要回查的消息。它支持分页查询（offset和limit参数），用于定时任务批量获取满足回查条件的事务消息。查询条件包括：状态为PREPARE、NextCheckTime已到期、未超过最大回查次数等。

**UpdateCheckStatus方法**批量更新回查后的状态。它接收一组事务消息和目标状态，批量更新这些消息的CheckCount（回查次数）和NextCheckTime（下次回查时间），用于回查任务的批量处理。

```go
// Repository层接口定义
type TxNotificationRepository interface {
    Create(ctx context.Context, notification domain.TxNotification) (uint64, error)
    FindCheckBack(ctx context.Context, offset, limit int) ([]domain.TxNotification, error)
    UpdateStatus(ctx context.Context, bizID int64, key string, 
        status domain.TxNotificationStatus, notificationStatus domain.SendStatus) error
    UpdateCheckStatus(ctx context.Context, txNotifications []domain.TxNotification, 
        notificationStatus domain.SendStatus) error
}
```

Sources: [tx_notification.go](internal/repository/tx_notification.go#L10-L15)

## 回查时间策略

事务消息的可靠性不仅依赖业务方的主动确认，还需要平台主动回查机制来处理"业务方未及时确认"的场景。回查时间策略通过指数退避算法动态计算下次回查时间，避免对业务方系统造成过大压力。

领域模型中的SetNextCheckBackTimeAndStatus方法实现了回查时间计算逻辑。它接收TxnConfig配置对象，从中提取RetryPolicy（重试策略），然后调用retry.NewRetry构造重试器。重试器根据当前CheckCount（已回查次数）计算下次回查的延迟时间。如果重试器返回成功，则更新NextCheckTime为当前时间加上延迟时间；如果重试器返回失败（表示已达最大重试次数），则将状态更新为TxNotificationStatusFail，整个事务消息宣告失败。

重试策略通常采用指数退避算法，例如初始延迟1秒、指数因子2、最大延迟300秒、最大重试次数10次。按照这种配置，回查时间序列为：1秒、2秒、4秒、8秒、16秒、32秒、64秒、128秒、256秒、300秒。总计约13分钟的回查窗口期，既给了业务方足够的确认时间，又避免了永久未确认消息的资源浪费。

```go
// 回查时间计算核心逻辑
func (t *TxNotification) SetNextCheckBackTimeAndStatus(txnCfg *TxnConfig) {
    nextTime, ok := t.nextCheckBackTime(txnCfg)
    if ok {
        // 可以重试，设置下次回查时间
        t.NextCheckTime = time.Now().Add(nextTime).UnixMilli()
    } else {
        // 不能重试，标记为失败
        t.NextCheckTime = 0
        t.Status = TxNotificationStatusFail
    }
}
```

这种设计的关键在于：回查不是无限期的，平台通过状态机和重试策略共同保证了事务消息最终会进入终态（COMMIT、CANCEL或FAIL），避免了系统中长期存在悬而未决的半消息。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L26-L39)

## 架构集成与服务协作

事务消息机制并非孤立存在，它需要与通知平台的其他模块紧密协作。TxNotificationService作为核心协调者，依赖多个基础设施组件完成完整的事务流程。

**配置服务**提供业务方的配置信息，包括事务策略配置。在预发送阶段，服务通过BizID获取配置，提取TxnConfig中的InitialDelay设置初始回查时间。配置服务通常结合本地缓存和远程配置中心，保证高并发场景下的配置读取性能。

**通知仓储**管理通知实体的生命周期。Commit阶段需要查询通知详情以判断发送类型，发送阶段需要更新通知状态。通过NotificationRepository接口，事务服务与底层数据存储解耦，支持多种数据库实现（MySQL、PostgreSQL等）。

**发送器**负责实际的消息发送。Commit阶段，如果消息类型为立即发送，服务直接调用Sender.Send同步发送。发送器内部实现了渠道选择、重试机制、熔断保护等高级特性，事务服务只需关注发送结果，无需处理发送细节。

**分布式锁**（dlock.Client）用于回查任务的并发控制。多个实例同时运行回查任务时，通过分布式锁保证同一时刻只有一个实例处理特定批次的消息，避免重复回查导致的业务方压力。

```go
// 服务依赖注入
func NewTxNotificationService(
    repo repository.TxNotificationRepository,
    configSvc config.BusinessConfigService,
    notiRepo repository.NotificationRepository,
    lock dlock.Client,
    sender sender.NotificationSender,
) TxNotificationService {
    return &txNotificationService{
        repo:      repo,
        configSvc: configSvc,
        notiRepo:  notiRepo,
        lock:      lock,
        sender:    sender,
    }
}
```

这种依赖注入设计使得各个组件职责清晰：事务服务只负责流程编排，配置服务负责配置读取，仓储负责数据持久化，发送器负责消息发送，分布式锁负责并发控制。每个组件都可以独立测试和替换，符合单一职责原则。

Sources: [tx_notification.go](internal/service/notification/tx_notification.go#L36-L49)

## 下一步深入

事务消息的预发送与确认机制奠定了"最终一致性"的基础，但完整的可靠性保障还需要**状态回查机制**来处理业务方未及时确认的场景。建议继续阅读 [状态回查：事务可靠性保障](9-zhuang-tai-hui-cha-shi-wu-ke-kao-xing-bao-zhang) 了解回查任务的调度策略、回查接口设计以及与业务方的协作模式。