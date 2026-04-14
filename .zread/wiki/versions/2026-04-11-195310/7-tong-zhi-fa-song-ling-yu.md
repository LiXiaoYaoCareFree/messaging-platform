本页介绍通知发送核心领域模型的定义与职责：Notification 实体结构、生命周期与校验；SendStatus 状态枚举；SendStrategyConfig 五种发送策略及其时间窗口计算；TxNotification 事务型通知的状态与回查重试机制。所有内容均不超出“通知发送领域”的职责边界，不涉及渠道供应商、模板配置、配额控制等独立页面话题。

## 通知聚合根与状态模型
Notification 是通知发送的聚合根，承载发送所需的完整上下文与状态。核心字段包括：ID（通知唯一标识）、BizID 与 Key（业务维度标识）、Receivers（接收者列表）、Channel（发送渠道）、Template（模板引用与渲染参数）、Status（发送状态）、ScheduledSTime/ScheduledETime（计划发送时间窗口）、Version、以及 SendStrategyConfig。实体方法 Validate 用于入参校验（BizID>0、Key 非空、Receivers 非空、Channel 合法、Template.ID/VersionID>0、Template.Params 非空、发送策略自身校验）。SetSendTime 根据发送策略计算时间窗口并填充到 ScheduledSTime/ScheduledETime；IsImmediate 判断是否为立即发送策略；ReplaceAsyncImmediate 将立即发送在异步场景中转换为默认 DEADLINE 策略。此外，MarshalReceivers/MarshalTemplateParams 提供序列化工具。SendStatus 采用字符串枚举，便于前后端、日志与存储的统一处理：PREPARE（准备中）、CANCELED（已取消）、PENDING（待发送）、SENDING（发送中）、SUCCEEDED（发送成功）、FAILED（发送失败）。该模型遵循“聚合内强一致性、聚合间最终一致性”的 DDD 思想，为后续发送策略与流程编排奠定基础。

Sources: [notification.go](internal/domain/notification.go#L1-L217)

## 发送策略与时间窗口
SendStrategyConfig 定义五种发送策略：IMMEDIATE（立即发送）、DELAYED（延迟发送）、SCHEDULED（定时发送）、TIME_WINDOW（时间窗口发送）、DEADLINE（截止日期发送）。核心方法 SendTimeWindow 返回最早与最晚发送时间：IMMEDIATE 返回 now 与 now+30min；DELAYED 返回 now 与 now+Delay；DEADLINE 返回 now 与 DeadlineTime；TIME_WINDOW 返回 StartTime/EndTime；SCHEDULED 返回 ScheduledTime±容忍度（当前为 ±3s）。Validate 按策略类型校验：DELAYED 需要 Delay>0；SCHEDULED 需要 ScheduledTime 未来；TIME_WINDOW 要求 StartTime 有效且早于 EndTime；DEADLINE 需要 DeadlineTime 未来。该设计使调度器与执行器无需关注具体策略细节，只需统一基于 ScheduledSTime/ScheduledETime 进行调度与投递，简化后续扩展（例如新增策略只需扩展枚举与方法分支）。API 层可通过 NewNotificationFromAPI 将 proto 定义映射到领域模型，分层清晰且便于后续从 protobuf 独立演进。

Sources: [send_notification.go](internal/domain/send_notification.go#L1-L97)

## 事务型通知与回查重试
TxNotification 用于事务型通知场景，支持“事务回查”模型。关键字段：TxID（事务标识）、Notification（创建的通知）、BizID/Key（业务维度）、Status（事务状态）、CheckCount（回查次数）、NextCheckTime（下一次回查时间戳）、Ctime/Utime。方法 SetNextCheckBackTimeAndStatus 根据 TxnConfig.RetryPolicy 计算下次回查时间；若重试策略耗尽，则将状态置为 FAIL 并将 NextCheckTime 置 0。事务状态常量：PREPARE（准备发送）、COMMIT（提交）、CANCEL（用户主动取消）、FAIL（多次重试后失败）。使用示例（伪代码）：创建 TxNotification(PREPARE) → 调用 SetNextCheckBackTimeAndStatus → 由调度器在 NextCheckTime 进行回查并推进状态。该模型契合“先持久化、后执行”的可靠消息模式，与下游消费者的幂等设计配合实现端到端可靠性。注意：回查策略的具体参数（间隔、上限）由 TxnConfig.RetryPolicy 提供，属于配置与策略细节，而非本领域职责范围。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L1-L66)

## 检索阅读建议
如需继续深入技术细节，建议按以下顺序阅读：

- 若需要理解如何根据策略进行执行编排与时间窗口调度：
  [定时任务与调度器](13-ding-shi-ren-wu-yu-diao-du-qi)

- 若需要了解上游 API 定义到领域模型的映射与 DTO 转换：
  [gRPC API设计与生成](6-grpc-apishe-ji-yu-sheng-cheng)

- 若需要掌握下游执行的幂等与重放保护：
  [幂等性设计](16-mi-deng-xing-she-ji)

- 若需要从整体视角把握通知域在整个架构中的位置：
  [领域驱动设计架构](5-ling-yu-qu-dong-she-ji-jia-gou)