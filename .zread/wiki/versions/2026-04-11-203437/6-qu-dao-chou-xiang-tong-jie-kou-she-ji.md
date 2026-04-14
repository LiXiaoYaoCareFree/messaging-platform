在现代通知平台架构中，**渠道抽象层**扮演着连接业务逻辑与第三方服务供应商的关键角色。它将短信、邮件、站内信等不同通知渠道的实现细节封装在统一接口背后，使得上层业务代码无需关心具体渠道的技术差异，同时为渠道扩展、智能路由和故障转移提供坚实的架构基础。

## 核心抽象：Channel 接口

整个渠道抽象体系建立在 **单一的 `Channel` 接口**之上，这个看似简单的设计蕴含着深刻的架构智慧。接口定义只有一个 `Send` 方法，接收领域对象 `Notification` 并返回发送结果，这种极简设计却支撑起了整个通知发送引擎的扩展性。策略模式在这里得到完美应用：每个具体渠道实现都遵循相同契约，高层模块通过依赖注入使用不同实现，运行时动态决定调用哪个渠道，而这一切对调用方完全透明。

```go
// Channel 渠道接口
type Channel interface {
    // Send 发送通知
    Send(ctx context.Context, notification domain.Notification) (domain.SendResponse, error)
}
```

接口的极简性带来显著优势：新增渠道类型时只需实现这一个方法，无需修改任何现有代码；测试环境可以轻松注入 Mock 实现；不同渠道的复杂实现细节被完全隔离在接口背后。这种设计遵循了接口隔离原则（ISP），避免臃肿接口带来的实现负担，每个渠道只需关注自己的发送逻辑。Sources: [channel.go](internal/service/channel/channel.go#L7-L12)

## 渠道类型体系

通知平台当前支持三种核心渠道类型，通过领域模型中的枚举常量定义。`Channel` 类型不仅包含类型标识，还封装了类型校验和快速判断方法，这种富类型设计保证了类型安全，避免在代码各处使用字符串常量比较带来的错误风险。

```go
// Channel 通知渠道
type Channel string

const (
    ChannelSMS   Channel = "SMS"    // 短信
    ChannelEmail Channel = "EMAIL"  // 邮件
    ChannelInApp Channel = "IN_APP" // 站内信
)

func (c Channel) IsValid() bool {
    return c == ChannelSMS || c == ChannelEmail || c == ChannelInApp
}

func (c Channel) IsSMS() bool {
    return c == ChannelSMS
}
```

每种渠道类型代表不同的技术特性和业务场景：短信渠道适合时效性强的验证码、营销通知；邮件渠道支持长文本、附件和富格式；站内信则用于应用内部的系统通知。这种三分类法覆盖了企业通知的主流场景，同时预留了扩展空间，后续可轻松添加推送通知（Push）、即时消息（IM）等新类型。Sources: [provider.go](internal/domain/provider.go#L9-L29)

## 分发器模式：统一入口

**Dispatcher 分发器**作为渠道路由中心，对外伪装成普通 Channel，内部维护着渠道类型到具体实现的映射表。这种设计模式实现了"一个接口，多种实现"的透明切换，调用方只需要面对统一的 Channel 接口，由 Dispatcher 负责根据通知对象的 Channel 字段路由到正确实现。

```go
// Dispatcher 渠道分发器，对外伪装成Channel，作为统一入口
type Dispatcher struct {
    channels map[domain.Channel]Channel
}

func (d *Dispatcher) Send(ctx context.Context, notification domain.Notification) (domain.SendResponse, error) {
    channel, ok := d.channels[notification.Channel]
    if !ok {
        return domain.SendResponse{}, fmt.Errorf("%w: %s", errs.ErrNoAvailableChannel, notification.Channel)
    }
    return channel.Send(ctx, notification)
}
```

分发器的工作流程简洁高效：从通知对象中提取 Channel 字段，查找对应的渠道实现，委托调用完成发送。当遇到不支持的渠道类型时，返回明确的错误信息。这种集中式路由机制带来三个优势：路由逻辑集中管理，避免在各处散落 if-else 分支；新增渠道只需向映射表注册，无需修改路由代码；渠道映射关系在启动时一次性构建，运行时零开销。

下面的架构图展示了渠道抽象的整体设计：

```mermaid
graph TB
    subgraph "调用层"
        Sender[NotificationSender<br/>发送服务]
    end
    
    subgraph "渠道抽象层"
        Dispatcher[Dispatcher<br/>渠道分发器]
        SMS[SMSChannel<br/>短信渠道]
        Email[EmailChannel<br/>邮件渠道]
        InApp[InAppChannel<br/>站内信渠道]
    end
    
    subgraph "领域模型"
        Notification[Notification<br/>通知对象]
        ChannelField[Channel 字段<br/>SMS/EMAIL/IN_APP]
    end
    
    Sender -->|调用| Dispatcher
    Dispatcher -->|路由| SMS
    Dispatcher -->|路由| Email
    Dispatcher -->|路由| InApp
    Notification -->|包含| ChannelField
    Dispatcher -.->|读取| ChannelField
    
    style Dispatcher fill:#f9f,stroke:#333,stroke-width:3px
    style SMS fill:#bbf,stroke:#333,stroke-width:2px
    style Email fill:#bbf,stroke:#333,stroke-width:2px
    style InApp fill:#bbf,stroke:#333,stroke-width:2px
```

Sources: [channel.go](internal/service/channel/channel.go#L15-L38)

## 基础渠道实现：模板方法模式

具体渠道实现采用 **模板方法模式**，将公共逻辑抽取到 `baseChannel` 结构体中，子类只需继承即可复用供应商选择和重试逻辑。这种设计将不变部分（供应商选择、重试循环）固化在基类，将变化部分（具体的供应商交互）延迟到子类，体现了面向对象设计的精髓。

```go
type baseChannel struct {
    builder provider.SelectorBuilder
}

func (s *baseChannel) Send(ctx context.Context, notification domain.Notification) (domain.SendResponse, error) {
    // 构建供应商选择器
    selector, err := s.builder.Build()
    if err != nil {
        return domain.SendResponse{}, fmt.Errorf("%w: %w", errs.ErrSendNotificationFailed, err)
    }

    // 重试循环：遍历可用供应商直到成功
    for {
        p, err1 := selector.Next(ctx, notification)
        if err1 != nil {
            return domain.SendResponse{}, fmt.Errorf("%w: %w", errs.ErrSendNotificationFailed, err1)
        }
        
        resp, err2 := p.Send(ctx, notification)
        if err2 == nil {
            return resp, nil
        }
        // 失败后继续尝试下一个供应商
    }
}
```

基类中的重试机制是高可用架构的关键组件：通过无限循环遍历供应商列表，遇到发送失败时自动切换到下一个可用供应商。这种"智能重试"策略避免了单点故障，当某个供应商服务中断或限流时，系统自动降级到备用渠道，保证通知最终送达。供应商选择器 `SelectorBuilder` 的抽象设计将在 [智能路由：渠道选择与降级策略](7-zhi-neng-lu-you-qu-dao-xuan-ze-yu-jiang-ji-ce-lue) 中详细解析。Sources: [sms.go](internal/service/channel/sms.go#L16-L34)

## 具体渠道实现：短信渠道示例

短信渠道作为典型的具体实现，通过组合方式继承 `baseChannel`，其构造函数接收供应商选择器构建器并初始化基类字段。虽然代码看似简单，但正是这种组合式继承（而非传统的类继承）让 Go 语言实现了灵活的代码复用。

```go
type smsChannel struct {
    baseChannel  // 组合基类
}

func NewSMSChannel(builder provider.SelectorBuilder) Channel {
    return &smsChannel{
        baseChannel{
            builder: builder,
        },
    }
}
```

实际生产中的短信渠道会引入更多特定逻辑：短信签名验证、模板参数渲染、运营商限流适配、回执状态追踪等。但这些差异都被完美封装在统一的 `Send` 方法背后，上层业务代码调用时无需关怀这些细节。邮件渠道和站内信渠道遵循相同的实现模式，各自处理特有的协议转换和业务逻辑。Sources: [sms.go](internal/service/channel/sms.go#L36-L49)

## 与发送服务的集成

渠道抽象层通过 **NotificationSender 接口**与上层业务逻辑对接，发送服务 `sender` 将 `channel.Channel` 作为依赖项注入。这种分层架构确保了关注点分离：发送服务负责状态管理、配额回滚、回调通知等业务编排；渠道层专注于与第三方服务的通信细节。

```go
type NotificationSender interface {
    Send(ctx context.Context, notification domain.Notification) (domain.SendResponse, error)
    BatchSend(ctx context.Context, notifications []domain.Notification) ([]domain.SendResponse, error)
}

type sender struct {
    repo        repository.NotificationRepository
    configSvc   configsvc.BusinessConfigService
    callbackSvc callback.Service
    channel     channel.Channel  // 注入渠道抽象
    taskPool    pool.TaskPool
}
```

发送服务的实现将渠道对象视为纯粹的发送工具：调用 `channel.Send` 后根据返回结果更新通知状态，成功则标记 `SUCCEEDED`，失败则回滚配额并标记 `FAILED`，最后触发回调通知业务方。单条发送和批量发送共用同一渠道实例，批量发送通过任务池并发调度，但每个通知最终都通过相同的渠道接口完成发送。Sources: [sender.go](internal/service/sender/sender.go#L19-L36)

## 通知领域对象：渠道上下文容器

`Notification` 领域对象作为贯穿整个发送流程的核心数据结构，携带了所有发送所需的上下文信息。其中 `Channel` 字段指导分 Dispatcher 进行路由决策，`Receivers` 列表提供目标地址，`Template` 提供内容渲染蓝图。

```go
type Notification struct {
    ID                 uint64             `json:"id"`
    BizID              int64              `json:"bizId"`
    Key                string             `json:"key"`
    Receivers          []string           `json:"receivers"`      // 接收者(手机/邮箱/用户ID)
    Channel            Channel            `json:"channel"`        // 发送渠道
    Template           Template           `json:"template"`       // 关联的模版
    Status             SendStatus         `json:"status"`         // 发送状态
    ScheduledSTime     time.Time          `json:"scheduledSTime"` // 计划发送开始时间
    ScheduledETime     time.Time          `json:"scheduledETime"` // 计划发送结束时间
    Version            int                `json:"version"`
    SendStrategyConfig SendStrategyConfig `json:"sendStrategyConfig"`
}
```

这种设计使得渠道选择逻辑高度内聚：通知对象自诞生起就明确知道应该通过哪个渠道发送，后续所有组件只需读取这个字段即可。业务方在创建通知时根据业务场景选择合适渠道（验证码选 SMS，系统公告选 IN_APP），平台负责保证该渠道的可用性和可靠性。Sources: [notification.go](internal/domain/notification.go#L37-L58)

## 扩展机制：新增渠道类型

当业务需要新增渠道类型（如推送通知 Push）时，开发者需要完成三个层次的工作。首先在领域模型中扩展 `Channel` 常量，保持类型定义的集中管理。其次实现 `Channel` 接口，可以组合 `baseChannel` 复用供应商选择逻辑，也可以完全自定义发送流程。最后在应用启动时向 Dispatcher 注册新渠道实例，建立类型到实现的映射关系。

| 扩展步骤 | 具体工作 | 关键文件 |
|---------|---------|---------|
| 类型定义 | 添加 Channel 常量和校验方法 | `internal/domain/provider.go` |
| 接口实现 | 实现 Send 方法，处理特定协议 | `internal/service/channel/push.go`（新建） |
| 注册映射 | 在启动代码中注册到 Dispatcher | `internal/ioc/provider.go` 或启动入口 |
| 供应商支持 | 定义供应商配置和选择器 | `internal/service/provider/` 及相关配置 |

这种扩展机制的成本极低：不需要修改任何现有代码，新渠道作为独立模块插入系统。开放-封闭原则（OCP）在这里得到充分体现：架构对扩展开放（新增渠道类型），对修改封闭（无需改动已有实现）。Sources: [provider.go](internal/domain/provider.go#L9-L29)

## 设计模式应用总结

渠道抽象层的架构设计体现了多种经典设计模式的精妙组合。**策略模式**允许运行时动态选择不同渠道实现，每种渠道都是一个独立策略。**模板方法模式**在 `baseChannel` 中固化了供应商选择和重试流程，子类自动继承这些能力。**门面模式**通过 `Dispatcher` 为复杂的渠道选择逻辑提供简化接口。**组合模式**让 `baseChannel` 成为可插拔组件，具体渠道通过组合而非继承获取能力。

这种多模式叠加的设计带来显著效果：代码复用率高，公共逻辑集中在基类；扩展性强，新增渠道成本极低；可测试性好，依赖接口而非实现；可维护性强，每个模块职责清晰。这些抽象不是过度设计，而是从实际业务需求中提炼出的架构智慧，支撑起亿级流量通知平台的稳定运行。

## 延伸阅读

理解渠道抽象后，下一步应该深入探索供应链管理的核心机制：**如何在多个供应商间进行智能选择和故障转移**。[智能路由：渠道选择与降级策略](7-zhi-neng-lu-you-qu-dao-xuan-ze-yu-jiang-ji-ce-lue) 将揭示 `SelectorBuilder` 的实现原理和加权轮询、降级熔断等高级策略。同时，了解渠道在完整发送流程中的位置可以阅读 [核心流程：发送一条通知](3-he-xin-liu-cheng-fa-song-tiao-tong-zhi)，学习领域对象设计可以参考 [领域模型：核心实体与业务抽象](5-ling-yu-mo-xing-he-xin-shi-ti-yu-ye-wu-chou-xiang)。