通知平台需要在多个渠道供应商之间进行智能路由选择，确保消息可靠送达的同时兼顾成本控制和性能优化。本文档深入解析路由决策机制、渠道选择策略以及失败降级方案，揭示平台如何在复杂场景下实现高可用通知服务。

## 路由架构设计

智能路由作为通知平台的核心组件，承担着渠道分配、负载均衡、故障转移等多重职责。整个路由体系采用分层设计，从上到下依次为发送层、路由层、渠道层和供应商层，每层各司其职，协同完成从业务请求到实际发送的完整链路。

Dispatcher 作为路由层的统一入口，对外伪装成普通 Channel 接口，内部维护着渠道到具体实现的映射关系。这种设计使得上层调用者无需关心路由细节，只需面向 Channel 接口编程，而路由决策被封装在 Dispatcher 内部。当 Send 方法接收到通知请求时，Dispatcher 根据通知对象中的 Channel 字段定位对应的渠道实现，完成请求分发。

Sources: [channel.go](internal/service/channel/channel.go#L16-L38)

路由决策的核心依据来源于 Notification 领域对象的 Channel 字段，该字段定义了三种基础渠道类型：短信（SMS）、邮件（EMAIL）和站内信（IN_APP）。每种渠道类型对应不同的技术实现和供应商体系，Channel 类型通过 String、IsValid、IsSMS、IsEmail、IsInApp 等方法提供类型判断能力，为后续路由逻辑提供决策基础。

Sources: [provider.go](internal/domain/provider.go#L9-L35)

```mermaid
graph TB
    A[NotificationSender] --> B[Channel Dispatcher]
    B --> C{Channel Type?}
    C -->|SMS| D[SMS Channel]
    C -->|EMAIL| E[Email Channel]
    C -->|IN_APP| F[InApp Channel]
    
    D --> G{Provider Selection}
    E --> H{Provider Selection}
    F --> I{Provider Selection}
    
    G --> J[Aliyun SMS]
    G --> K[Tencent SMS]
    G --> L[Other SMS Provider]
    
    H --> M[SendGrid]
    H --> N[Aliyun Email]
    
    I --> O[Internal Message Queue]
    
    J --> P[Success/Fail Callback]
    K --> P
    L --> P
    M --> P
    N --> P
    O --> P
    
    style B fill:#e1f5ff,stroke:#01579b
    style C fill:#fff3e0,stroke:#e65100
    style G fill:#f3e5f5,stroke:#4a148c
    style H fill:#f3e5f5,stroke:#4a148c
    style I fill:#f3e5f5,stroke:#4a148c
```

## 渠道选择机制

渠道选择并非简单的类型匹配，而是综合考虑渠道特性、业务需求和用户配置的多维决策过程。Provider 领域模型承载着供应商的完整信息，包括权重、QPS限制、每日限额等关键参数，这些参数为智能选择提供数据支撑。

权重参数在多供应商场景下发挥着关键作用。当同一渠道存在多个可用供应商时，系统可根据权重值进行加权随机选择或轮询调度，实现流量在不同供应商之间的合理分配。QPSLimit 和 DailyLimit 则提供了流量控制的上限值，防止因突发流量导致供应商接口超限或产生额外费用。

Sources: [provider.go](internal/domain/provider.go#L54-L70)

Provider 的 Validate 方法确保了必需参数的完整性，包括名称、渠道类型、API入口地址、密钥信息的校验，以及权重和服务限制参数的合法性检查。这种前置校验避免了运行时因配置缺失导致的路由失败。

Sources: [provider.go](internal/domain/provider.go#L73-L107)

### 渠道能力矩阵

不同渠道在送达率、延迟、成本和适用场景上呈现显著差异，渠道选择需要综合评估这些维度：

| 渠道类型 | 平均送达率 | 平均延迟 | 单条成本 | 适用场景 | 技术实现复杂度 |
|---------|-----------|---------|---------|---------|--------------|
| SMS | 98%+ | 秒级 | 高 | 验证码、紧急通知 | 低 |
| EMAIL | 95%+ | 分钟级 | 低 | 营销通知、报表 | 中 |
| IN_APP | 99%+ | 毫秒级 | 极低 | 系统消息、互动通知 | 中 |

实际场景中，渠道选择往往需要考虑业务方的配置偏好、用户的接收习惯以及成本预算约束。平台提供的路由策略允许在 Channel 层面插入自定义选择逻辑，例如优先使用低成本渠道、根据用户标签选择渠道、或在特定时段启用备用渠道。

## 故障转移策略

当渠道或供应商发生故障时，系统需要快速响应并执行降级策略，最大限度保障通知送达。failover 模块提供了基础的重试和节点遍历机制，Selector 结构体展示了两种不同的故障转移实现思路。

InvokeV1 方法采用固定重试次数的策略，通过原子计数器实现轮询式的节点切换。每次调用时，计数器自增并对节点数量取模，得到下一个目标节点的索引。当某个节点发送失败时，系统会继续尝试下一个节点，直到达到最大重试次数（默认3次）或成功为止。这种方式简单直接，适合节点数量较少且故障概率较低的场景。

Sources: [selector.go](internal/demo/failover/selector.go#L26-L37)

Invoke 方法则采用全节点遍历策略，确保在极端情况下尝试所有可用节点。通过记录起始位置并循环遍历，系统能够覆盖所有备选节点。这种策略虽然增加了重试次数，但大幅提升了极端故障场景下的成功概率。

Sources: [selector.go](internal/demo/failover/selector.go#L14-L24)

```mermaid
flowchart TD
    Start[接收发送请求] --> SelectNode[选择下一个节点]
    SelectNode --> Send[调用节点发送]
    Send --> CheckResult{发送结果?}
    
    CheckResult -->|成功| ReturnSuccess[返回成功响应]
    CheckResult -->|失败| CheckRetry{还有未尝试节点?}
    
    CheckRetry -->|是| SelectNode
    CheckRetry -->|否| ReturnFailure[返回失败错误]
    
    ReturnSuccess --> UpdateMetrics[更新成功指标]
    ReturnFailure --> LogError[记录失败日志]
    UpdateMetrics --> End[处理结束]
    LogError --> End
    
    style Start fill:#e8f5e9,stroke:#2e7d32
    style CheckResult fill:#fff3e0,stroke:#e65100
    style CheckRetry fill:#fff3e0,stroke:#e65100
    style ReturnSuccess fill:#c8e6c9,stroke:#2e7d32
    style ReturnFailure fill:#ffcdd2,stroke:#c62828
```

故障转移的核心挑战在于如何快速识别失败节点并有效隔离。虽然示例代码中 Node 结构体的 Health 方法被注释，但实际生产环境中需要完善健康检查机制，定期探测节点可用性，及时剔除异常节点，避免无效重试造成的资源浪费。

Sources: [selector.go](internal/demo/failover/selector.go#L39-L47)

## 降级策略体系

降级策略不仅包括供应商层面的故障转移，还涉及更深层次的渠道降级和业务降级。当主渠道全面不可用时，系统可能需要降级到备用渠道；当所有渠道均无法送达时，系统需要记录落库并安排重试。

### 多级降级决策表

| 降级级别 | 触发条件 | 降级动作 | 数据一致性要求 | 业务影响 |
|---------|---------|---------|---------------|---------|
| 供应商降级 | 单供应商故障率 > 阈值 | 切换备用供应商 | 强一致 | 低 |
| 渠道降级 | 主渠道所有供应商不可用 | 启用备用渠道 | 最终一致 | 中 |
| 业务降级 | 所有渠道不可达 | 写入失败队列 | 强一致 | 高 |
| 兜底降级 | 队列处理失败 | 持久化到数据库 | 强一致 | 极高 |

实际的降级执行需要结合业务方的服务等级协议（SLA），对于高优先级通知，可能采用同步重试并立即降级；对于普通通知，可异步重试并在多次失败后告警。发送器在接收到发送失败结果后，需要更新通知状态并回退配额，确保资源计数的准确性。

Sources: [sender.go](internal/service/sender/sender.go#L52-L65)

### 状态管理与回调机制

发送完成后，无论成功或失败，都需要及时更新通知状态并触发回调。Send 方法在执行渠道发送后，根据结果更新 Notification 对象的 Status 字段，并通过 Repository 层将状态持久化到数据库。失败时调用 MarkFailed，成功时调用 MarkSuccess，这两种操作分别处理配额退还和状态标记。

Sources: [sender.go](internal/service/sender/sender.go#L53-L65)

回调机制确保业务方能实时感知通知结果。callbackSvc.SendCallbackByNotification 方法在状态更新成功后被调用，将发送结果推送到业务方配置的回调地址。这种设计实现了通知平台与业务系统的解耦，允许业务方根据结果执行后续流程。

Sources: [sender.go](internal/service/sender/sender.go#L70)

## 批量发送的路由优化

批量发送场景下的路由策略需要额外考虑并发控制和资源竞争。BatchSend 方法通过任务池并发执行发送任务，每个通知独立路由到对应渠道，同时维护成功和失败两个结果集合，通过互斥锁保护并发写入。

Sources: [sender.go](internal/service/sender/sender.go#L68-L127)

批量场景的降级策略更加复杂，因为部分成功部分失败是常态。系统需要准确记录每条通知的发送结果，批量更新状态时保持事务一致性，并针对批量结果执行批量回调。getUpdatedNotifications 方法从数据库中查询通知的最新版本号，确保状态更新的乐观锁机制正常工作。

Sources: [sender.go](internal/service/sender/sender.go#L130-L142)

batchUpdateStatus 方法将成功和失败的通知分批更新到数据库，这种分离处理避免了混在一起导致的逻辑混乱。BatchUpdateStatusSucceededOrFailed 作为数据库操作，需要在一次事务中完成两类状态的更新，保证数据一致性。

Sources: [sender.go](internal/service/sender/sender.go#L145-L161)

```mermaid
sequenceDiagram
    participant Client
    participant Sender
    participant Channel
    participant Provider
    participant Repository
    participant Callback
    
    Client->>Sender: BatchSend(notifications)
    
    loop 并发发送每条通知
        Sender->>Channel: Send(notification)
        Channel->>Provider: Routing to provider
        Provider-->>Channel: Response
        Channel-->>Sender: SendResponse
        
        alt 发送成功
            Sender->>Sender: 记录到成功列表
        else 发送失败
            Sender->>Sender: 记录到失败列表
        end
    end
    
    Sender->>Repository: BatchGetByIDs(获取版本号)
    Repository-->>Sender: notificationsMap
    
    Sender->>Repository: BatchUpdateStatus(success, failed)
    Repository-->>Sender: 更新成功
    
    Sender->>Callback: SendCallbackByNotifications
    Callback-->>Sender: 回调完成
    
    Sender-->>Client: []SendResponse
```

## 路由策略的扩展方向

当前实现的路由机制主要基于渠道类型进行简单分发，实际生产环境可能需要更复杂的路由策略。例如基于地理位置的就近路由、基于时间段的分时路由、基于成本的智能路由等。这些扩展可以通过在 Dispatcher 和 Channel 之间插入策略层来实现，策略层根据上下文信息动态选择目标渠道。

权重的精细化利用是另一个优化方向。当前 Provider 模型定义了 Weight 字段，但路由层尚未充分利用该参数。引入加权轮询或一致性哈希算法，可以在多供应商场景下实现更合理的流量分配，避免低权重供应商过载或高权重供应商资源闲置。

Sources: [provider.go](internal/domain/provider.go#L62)

限流降级机制有待完善。QPSLimit 和 DailyLimit 字段为限流提供了参数基础，但实际限流逻辑需要在路由决策前执行，当供应商接近限额时提前触发降级，而非等待接口返回限流错误。这种预先降级策略能显著改善用户体验，减少失败重试的系统开销。

Sources: [provider.go](internal/domain/provider.go#L63-L64)

如需了解渠道接口的详细设计和实现细节，请参阅 [渠道抽象：统一接口设计](6-qu-dao-chou-xiang-tong-jie-kou-she-ji)。故障转移的完整实现和高可用保障机制，可参考 [故障转移：容错机制与降级方案](17-gu-zhang-zhuan-yi-rong-cuo-ji-zhi-yu-jiang-ji-fang-an)。