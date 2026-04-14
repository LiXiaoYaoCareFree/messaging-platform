本文以初学者视角梳理通知平台的核心发送链条：从 gRPC 入口接收请求、到领域对象构建与验证、再到同步与异步发送路径的选择与执行。范围不涵盖配额限流、熔断降级、分库分表、链路追踪与部署运维等高级主题，这些内容将在后续章节详细展开。

## 从 gRPC 请求到领域对象

平台对外暴露 gRPC 服务，提供同步发送和异步发送两类入口。服务端定义于 internal/api/grpc/server.go，通过 Server 组合了通知查询服务与发送服务等依赖，并统一在入口处从上下文中解析业务身份与构建领域对象。在构建过程中：

- 从上下文解析 JWT Token 获得业务方标识，作为后续权限控制的基础。
- 将 Proto 请求体转换为领域模型 Notification，并对关键字段执行必填与格式校验。
- 通过模板服务校验模板是否已发布，若模板未发布则直接返回参数错误。
- 对发送策略进行校验，保证延迟时长、定时时间、时间窗口、截止时间等配置符合业务约束。

Sources: [internal/api/grpc/server.go](internal/api/grpc/server.go#L1-L200)

领域模型 Notification 由三个核心部分构成：

- 业务身份：BizID 在网关层由 Token 解析，Key 由调用方在业务内唯一指定。
- 目标与内容：Receivers 为接收者列表，Channel 为渠道类型，Template 携带模板 ID、版本 ID 与渲染参数。
- 发送策略：SendStrategyConfig 描述何时或如何发送，ScheduledSTime/ScheduledETime 则由策略计算出最早与最晚发送时间。

Sources: [internal/domain/notification.go](internal/domain/notification.go#L1-L200)

发送策略与时间窗口在 internal/domain/send_notification.go 中定义，包含五种策略类型与对应的时间窗口计算逻辑，帮助平台在合适的时机调度任务，同时保证业务语义不被破坏。

Sources: [internal/domain/send_notification.go](internal/domain/send_notification.go#L1-L97)

## 发送策略分类与流转

发送策略决定了一条通知的调度时机与窗口边界。平台支持以下五种策略，初学者可以通过下表快速理解：

| 策略类型 | 触发条件 | 时间窗口计算规则 | 适用场景 |
|---------|---------|----------------|---------|
| IMMEDIATE | 立即发送 | 以当前时刻为起点，默认窗口 30 分钟内完成 | 验证码、即时提醒 |
| DELAYED | 延迟发送 | 以当前时刻为起点，结束时间为当前时间加上延迟时长 | 延迟营销、二次催促 |
| SCHEDULED | 定时发送 | 以调度时间为中心，允许前后各 3 秒误差 | 定时活动通知 |
| TIME_WINDOW | 时间窗口发送 | 使用 StartTime 与 EndTime 明确边界 | 在指定时间段内发送 |
| DEADLINE | 截止日期发送 | 以当前时刻为起点，截止时间为用户指定时间 | 限时任务提醒 |

五种策略通过统一接口 SendTimeWindow() 计算出最早发送时间与最晚发送时间，便于调度器在窗口内选择最佳执行时机。初学者可将其理解为“何时可以开始发送、最晚何时必须完成”的边界约束。

Sources: [internal/domain/send_notification.go](internal/domain/send_notification.go#L1-L97)

## 同步发送流程

同步发送接口用于对响应时延敏感且即时性要求较高的场景，典型时序如下：

```mermaid
sequenceDiagram
    participant Client as 客户端
    participant Server as gRPC Server
    participant SendSvc as SendService
    participant TemplateSvc as TemplateService
    participant Repo as Repository

    Client->>Server: SendNotification(request)
    Server->>Server: 解析 BizID<br>从 Token 中提取
    Server->>TemplateSvc: GetTemplateByID(ctx, templateID)
    TemplateSvc-->>Server: 模板信息
    Server->>Server: 构建领域对象<br>校验模板状态
    Server->>SendSvc: SendNotification(ctx, notification)
    SendSvc->>Repo: 保存通知记录
    Repo-->>SendSvc: 返回通知ID与状态
    SendSvc-->>Server: SendResponse
    Server-->>Client: 返回结果
```

要点说明：

- 网关层通过 Token 提取业务身份，避免业务方在请求体中手动传递敏感信息。
- 模板服务确保模板已发布且对应版本可用，未发布模板将直接导致参数错误。
- 同步路径通常用于立即发送策略，当策略为批量或窗口时，服务层可能选择投递到异步流程。

Sources: [internal/api/grpc/server.go](internal/api/grpc/server.go#L1-L200)

## 异步发送与事务通知流程

异步发送适用于不需要立即确认结果、或需要批量处理的场景。初学者需要理解两个关键概念：

- 状态流转：从准备状态 PREPARE 进入待发送状态 PENDING，再由调度器在窗口内推进到发送状态 SENDING，最终达到成功 SUCCEEDED 或失败 FAILED。
- 事务通知：保证通知发送与业务操作的一致性，分为预发送和确认两个阶段。

异步事务通知的处理流程（简化版）：

```mermaid
sequenceDiagram
    participant Client as 业务系统
    participant Server as gRPC Server
    participant SendSvc as SendService
    participant Repo as Repository
    participant Scheduler as 调度器
    participant Sender as 发送器

    Client->>Server: PrepareSend(request)
    Server->>SendSvc: 创建半消息
    SendSvc->>Repo: 保存状态=PREPARE
    Repo-->>SendSvc: 返回通知ID
    SendSvc-->>Server: 返回ID
    Server-->>Client: 返回通知ID
    Note over Client: 执行本地业务逻辑
    Client->>Server: CommitSend(notificationID)
    Server->>SendSvc: 确认发送
    SendSvc->>Repo: 更新状态=PENDING
    loop 调度循环
        Scheduler->>Repo: 查询待发送通知
        Scheduler->>Sender: 执行发送
        Sender-->>Scheduler: 返回结果
        Scheduler->>Repo: 更新最终状态
    end
```

事务通知的核心保障：

- 预发送阶段仅完成数据持久化，状态保持为 PREPARE，确保业务系统可以安全执行本地事务。
- 确认阶段提交后，状态才流转为 PENDING，然后由调度器接管后续流程。
- 如需回滚，调用 CancelSend 使状态变迁为 CANCELED，避免被调度到。

初学者可将该过程理解为“先登记、再确认、最后统一调度”的可靠性模式，用于在分布式环境中保证通知与业务操作的一致性。

Sources: [internal/api/grpc/server.go](internal/api/grpc/server.go#L1-L200)

Sources: [internal/service/notification/notification.go](internal/service/notification/notification.go#L1-L53)

Sources: [internal/domain/send_notification.go](internal/domain/send_notification.go#L1-L97)

## 初学者快速接入要点

对于刚刚接触通知平台的开发者，建议从以下几个点入手：

- 通过 gRPC 客户端调用 SendNotification 尝试立即发送一条短信或站内信，理解请求体中必须填充的字段与模板版本的概念。
- 使用 SendNotificationAsync 提交一条异步通知，观察数据库中通知记录的状态流转，从 PREPARE 到 PENDING 再到最终状态。
- 在测试环境模拟事务流程：先 PrepareSend，然后 CommitSend 或 CancelSend，观察平台在不同操作下的行为差异。
- 阅读领域模型文件中 Validate 与 SendTimeWindow 的实现，理解平台在入口处做的数据完整性保证与时间窗口计算逻辑。

Sources: [internal/domain/notification.go](internal/domain/notification.go#L1-L200)

Sources: [internal/domain/send_notification.go](internal/domain/send_notification.go#L1-L97)

## 接下来可以阅读

当您熟悉了本页的核心流程后，建议按目录顺序继续阅读：

- [架构总览：分层设计与模块职责](4-jia-gou-zong-lan-fen-ceng-she-ji-yu-mo-kuai-zhi-ze) — 理解 Service、Dispatcher、Repository 等层次职责与协作方式。
- [领域模型：核心实体与业务抽象](5-ling-yu-mo-xing-he-xin-shi-ti-yu-ye-wu-chou-xiang) — 深入 Notification、Provider、Channel 等领域抽象的设计理念。
- [事务消息：预发送与确认机制](8-shi-wu-xiao-xi-yu-fa-song-yu-que-ren-ji-zhi) — 进一步学习分布式事务通知的实现细节与回查机制。

这些页面将帮助您从“知道如何发一条通知”升级为“理解平台如何组织代码与保障可靠性”。在后续章节中，我们还将围绕配额、限流、熔断、分库分表、可观测性、配置与部署等主题展开，逐步构建起对亿级流量通知平台的完整认知。

Sources: [internal/api/grpc/server.go](internal/api/grpc/server.go#L1-L200)

Sources: [internal/service/notification/notification.go](internal/service/notification/notification.go#L1-L53)

Sources: [internal/domain/notification.go](internal/domain/notification.go#L1-L200)