领域模型是通知平台的核心抽象层，承载了业务语义的表达与业务规则的封装。本页面深入剖析领域层的关键实体设计、状态流转机制以及业务抽象模式，帮助开发者理解系统的业务内核与设计哲学。

## 领域模型概览

通知平台的领域模型围绕通知生命周期展开，形成了以 Notification 为核心、多个支撑实体协同运作的架构。**核心实体包括 Notification（通知）、Provider（供应商）、ChannelTemplate（渠道模板）三大主体**，辅以 TxNotification（事务通知）、SendStrategyConfig（发送策略）等专业化抽象，共同支撑起完整的通知业务流程。

Sources: [notification.go](internal/domain/notification.go#L16-L45), [provider.go](internal/domain/provider.go#L1-L107), [template.go](internal/domain/template.go#L137-L163)

## Notification：通知核心实体

Notification 是通知平台最核心的领域对象，**承载了通知从创建、调度到发送完成的完整生命周期状态与业务规则**。其设计体现了领域驱动设计（DDD）中"充血模型"的理念，不仅包含数据属性，更封装了丰富的业务行为。

### 核心属性与业务语义

Notification 实体包含关键字段：**ID（全局唯一标识）、BizID（业务方标识）、Key（业务内唯一键）共同构成了通知的三层定位体系**，确保在不同层级都能精准定位通知对象。Receivers 字段支持批量接收者场景，Channel 字段定义发送渠道类型（SMS/EMAIL/IN_APP），Template 字段封装模板引用与渲染参数，Status 字段驱动状态机流转。

```go
type Notification struct {
    ID                 uint64             `json:"id"`             // 通知唯一标识
    BizID              int64              `json:"bizId"`          // 业务唯一标识
    Key                string             `json:"key"`            // 业务内唯一标识
    Receivers          []string           `json:"receivers"`      // 接收者(手机/邮箱/用户ID)
    Channel            Channel            `json:"channel"`        // 发送渠道
    Template           Template           `json:"template"`       // 关联的模版
    Status             SendStatus         `json:"status"`         // 发送状态
    ScheduledSTime     time.Time          `json:"scheduledSTime"` // 计划发送开始时间
    ScheduledETime     time.Time          `json:"scheduledETime"` // 计划发送结束时间
    Version            int                `json:"version"`        // 版本号
    SendStrategyConfig SendStrategyConfig `json:"sendStrategyConfig"`
}
```

Sources: [notification.go](internal/domain/notification.go#L34-L46)

### 状态机设计与流转

通知状态采用 SendStatus 枚举定义，**设计体现了从准备到完成的双向流转能力**：PREPARE（准备中）→ PENDING（待发送）→ SENDING（发送中）→ SUCCEEDED/FAILED（终态），同时支持 CANCELED 取消状态。这种设计既保证了正向业务流程的完整性，又提供了异常场景下的状态回退机制。

```go
const (
    SendStatusPrepare   SendStatus = "PREPARE"   // 准备中
    SendStatusCanceled  SendStatus = "CANCELED"  // 已取消
    SendStatusPending   SendStatus = "PENDING"   // 待发送
    SendStatusSending   SendStatus = "SENDING"   // 发送中
    SendStatusSucceeded SendStatus = "SUCCEEDED" // 发送成功
    SendStatusFailed    SendStatus = "FAILED"    // 发送失败
)
```

Sources: [notification.go](internal/domain/notification.go#L18-L26)

### 业务行为封装

Notification 实体封装了多个核心业务方法：**Validate() 方法实施完整的业务规则校验**，覆盖 BizID、Key、Receivers、Channel、Template 等关键字段的合法性检查；SetSendTime() 方法根据发送策略配置计算实际发送时间窗口；IsImmediate() 和 ReplaceAsyncImmediate() 方法协同处理立即发送与异步转化的场景。

```go
func (n *Notification) Validate() error {
    if n.BizID <= 0 {
        return fmt.Errorf("%w: BizID = %d", errs.ErrInvalidParameter, n.BizID)
    }
    if n.Key == "" {
        return fmt.Errorf("%w: Key = %q", errs.ErrInvalidParameter, n.Key)
    }
    if len(n.Receivers) == 0 {
        return fmt.Errorf("%w: Receivers= %v", errs.ErrInvalidParameter, n.Receivers)
    }
    // ... 更多校验规则
    return nil
}
```

Sources: [notification.go](internal/domain/notification.go#L60-L93)

## Provider：供应商资源抽象

Provider 实体抽象了第三方通知服务供应能力，**将不同供应商的异构接口统一为标准化的资源模型**。该实体不仅记录了供应商的基础配置信息，更通过 Weight（权重）、QPSLimit（QPS 限制）、DailyLimit（每日限额）等字段实现了精细化的资源控制与调度策略。

### 供应商核心属性

Provider 实体包含三类核心属性：**基础身份属性**（ID、Name、Channel）定义供应商的身份与能力范围；**连接配置属性**（Endpoint、APIKey、APISecret、APPID、RegionID）封装不同供应商的认证与连接参数；**资源控制属性**（Weight、QPSLimit、DailyLimit、Status）支撑流量分配与限流熔断机制。

```go
type Provider struct {
    ID int64
    Name    string  // 供应商名称
    Channel Channel // 支持的渠道
    
    Endpoint  string
    RegionID  string
    APIKey    string
    APISecret string
    APPID     string
    
    Weight     int
    QPSLimit   int
    DailyLimit int
    
    AuditCallbackURL string
    Status           ProviderStatus
}
```

Sources: [provider.go](internal/domain/provider.go#L58-L77)

### 状态管理与健康检查

ProviderStatus 定义了 ACTIVE（激活）和 INACTIVE（未激活）两种状态，**通过状态切换实现供应商的动态上线与下线能力**。Validate() 方法执行完整的配置合法性校验，确保供应商资源在投入使用前满足必要的配置完整性要求。

Sources: [provider.go](internal/domain/provider.go#L33-L42), [provider.go](internal/domain/provider.go#L79-L107)

## ChannelTemplate：模板版本化管理

ChannelTemplate 实体实现了通知模板的生命周期管理，**特别引入了版本化发布机制与审核流程控制**。该实体支持模板的多版本共存、审核状态流转、活跃版本切换等复杂业务场景，为通知内容的规范化管理提供了领域层面的支撑。

### 模板属性与版本关联

ChannelTemplate 实体包含 OwnerID 和 OwnerType 字段实现多租户所有权管理，**Channel 和 BusinessType 字段定义了模板的适用范围与业务场景类型**（推广营销、通知、验证码）。ActiveVersionID 字段指向当前激活的模板版本，Versions 切片承载所有历史版本，形成完整的版本链。

```go
type ChannelTemplate struct {
    ID              int64
    OwnerID         int64
    OwnerType       OwnerType
    Name            string
    Description     string
    Channel         Channel
    BusinessType    BusinessType
    ActiveVersionID int64
    Ctime           int64
    Utime           int64
    
    Versions []ChannelTemplateVersion
}
```

Sources: [template.go](internal/domain/template.go#L137-L151)

### 审核状态机与版本发布

AuditStatus 定义了 PENDING（待审核）、IN_REVIEW（审核中）、REJECTED（已拒绝）、APPROVED（已通过）四种状态，**实现了模板内容从提交到发布的完整审核流程**。HasPublished()、ActiveVersion()、HasApprovedVersion() 等方法提供了版本可用性检查能力，GetVersion() 和 GetProvider() 方法支持特定版本与供应商关联的查询。

```go
const (
    AuditStatusPending  AuditStatus = "PENDING"
    AuditStatusInReview AuditStatus = "IN_REVIEW"
    AuditStatusRejected AuditStatus = "REJECTED"
    AuditStatusApproved AuditStatus = "APPROVED"
)
```

Sources: [template.go](internal/domain/template.go#L11-L26), [template.go](internal/domain/template.go#L180-L238)

## TxNotification：事务通知机制

TxNotification 实体是事务消息机制的核心领域对象，**封装了分布式事务场景下通知发送的预备、提交、回滚与状态回查机制**。该实体通过 TxID（事务 ID）与业务事务关联，CheckCount 和 NextCheckTime 字段驱动了事务状态回查的重试策略。

### 事务状态与回查机制

TxNotificationStatus 定义了 PREPARE（准备发送）、COMMIT（提交）、CANCEL（取消）、FAIL（失败）四种状态，**映射了事务消息的生命周期阶段**。SetNextCheckBackTimeAndStatus() 方法基于配置的重试策略计算下次回查时间，将回查次数与回查间隔纳入领域规则管理，确保事务最终一致性。

```go
type TxNotification struct {
    TxID         int64
    Notification Notification
    BizID        int64
    Key          string
    Status       TxNotificationStatus
    CheckCount   int
    NextCheckTime int64
    Ctime        int64
    Utime        int64
}

func (t *TxNotification) SetNextCheckBackTimeAndStatus(txnCfg *TxnConfig) {
    nextTime, ok := t.nextCheckBackTime(txnCfg)
    if ok {
        t.NextCheckTime = time.Now().Add(nextTime).UnixMilli()
    } else {
        t.NextCheckTime = 0
        t.Status = TxNotificationStatusFail
    }
}
```

Sources: [tx_notification.go](internal/domain/tx_notification.go#L9-L43)

## Channel：渠道抽象体系

Channel 类型定义了通知平台支持的三种核心渠道：**SMS（短信）、EMAIL（邮件）、IN_APP（站内信）**。该类型通过 IsValid()、IsSMS()、IsEmail()、IsInApp() 等方法实现了渠道类型的验证与判断逻辑，为后续的渠道路由与供应商选择提供了类型安全保障。

```go
type Channel string

const (
    ChannelSMS   Channel = "SMS"
    ChannelEmail Channel = "EMAIL"
    ChannelInApp Channel = "IN_APP"
)

func (c Channel) IsValid() bool {
    return c == ChannelSMS || c == ChannelEmail || c == ChannelInApp
}
```

Sources: [provider.go](internal/domain/provider.go#L11-L28)

## 领域模型关系图谱

以下 Mermaid 类图展示了核心领域实体之间的关联关系与职责划分：

```mermaid
classDiagram
    class Notification {
        +uint64 ID
        +int64 BizID
        +string Key
        +[]string Receivers
        +Channel Channel
        +Template Template
        +SendStatus Status
        +Validate() error
        +SetSendTime()
        +IsImmediate() bool
    }
    
    class TxNotification {
        +int64 TxID
        +Notification Notification
        +TxNotificationStatus Status
        +int CheckCount
        +int64 NextCheckTime
        +SetNextCheckBackTimeAndStatus()
    }
    
    class Provider {
        +int64 ID
        +string Name
        +Channel Channel
        +string Endpoint
        +int Weight
        +int QPSLimit
        +int DailyLimit
        +ProviderStatus Status
        +Validate() error
    }
    
    class ChannelTemplate {
        +int64 ID
        +int64 OwnerID
        +Channel Channel
        +BusinessType BusinessType
        +int64 ActiveVersionID
        +[]ChannelTemplateVersion Versions
        +ActiveVersion()
        +HasApprovedVersion()
    }
    
    class Channel {
        <<enumeration>>
        SMS
        EMAIL
        IN_APP
        +IsValid() bool
    }
    
    class SendStatus {
        <<enumeration>>
        PREPARE
        PENDING
        SENDING
        SUCCEEDED
        FAILED
        CANCELED
    }
    
    Notification --> Channel
    Notification --> Template
    Notification --> SendStatus
    TxNotification --> Notification
    Provider --> Channel
    ChannelTemplate --> Channel
    ChannelTemplate --> ChannelTemplateVersion
```

Sources: [notification.go](internal/domain/notification.go#L34-L46), [tx_notification.go](internal/domain/tx_notification.go#L9-L26), [provider.go](internal/domain/provider.go#L58-L77), [template.go](internal/domain/template.go#L137-L151)

## 领域模型设计原则总结

通知平台的领域模型设计遵循了 **DDD 战略设计与战术设计的核心原则**，体现为以下设计要点：**职责单一原则**下，Notification、Provider、ChannelTemplate 各自聚焦通知发送、供应能力、模板管理三大核心职责；**充血模型理念**驱动实体封装业务行为而非贫血数据容器；**状态机模式**保证业务流程的可追溯性与一致性；**版本化管理机制**实现模板的安全发布与回滚能力；**事务消息抽象**将分布式事务复杂性纳入领域模型统一管理。

## 下一步阅读建议

理解领域模型后，建议按照以下路径深入探索通知平台的架构设计：

- **渠道抽象设计**：阅读 [渠道抽象：统一接口设计](6-qu-dao-chou-xiang-tong-jie-kou-she-ji) 了解如何将 Notification 和 Provider 映射到统一的渠道接口
- **事务消息机制**：阅读 [事务消息：预发送与确认机制](8-shi-wu-xiao-xi-yu-fa-song-yu-que-ren-ji-zhi) 深入理解 TxNotification 的完整工作流程
- **发送策略体系**：阅读 [调度模式：立即发送与定时发送](10-diao-du-mo-shi-li-ji-fa-song-yu-ding-shi-fa-song) 了解 SendStrategyConfig 的设计与实现
- **数据持久化**：阅读 [数据访问层：Repository 模式](21-shu-ju-fang-wen-ceng-repository-mo-shi) 了解领域对象如何持久化到存储层