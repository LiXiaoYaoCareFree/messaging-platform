配额管理是通知平台资源控制的核心机制，通过对业务方的发送容量进行规划与限制，保障平台在多租户场景下的资源公平分配与稳定运行。本文聚焦配额的领域建模、存储层次与容量周期治理策略。

## 配额领域模型

配额实体以业务方与渠道为约束维度，承载可用容量的语义。核心字段包括 BizID（业务方标识）、Quota（可用容量）、Channel（渠道类型）。该模型体现多维度容量规划的设计：同一业务方可在不同渠道（如短信、邮件）下设置独立配额，便于精细化容量管理。

Sources: [quota.go](internal/domain/quota.go#L1-L8)

## 存储与访问层次

配额访问层提供统一的 Repository 抽象，支持创建或更新配额、按业务方与渠道检索两个关键能力。V1 实现通过 DAO 将领域对象映射到数据实体并落库；V2 实现则引入缓存层，加速高频查询场景，减少对底层存储的直接压力。分层抽象使平台能够在数据库与缓存之间灵活切换或组合，支撑容量规划策略的多级存储方案。

Sources: [quota.go](internal/repository/quota.go#L1-L46)

Sources: [quota_v2.go](internal/repository/quota_v2.go#L1-L25)

Sources: [cache](internal/repository/cache)

## 容量周期治理策略

配额采用按月重置的周期策略，由月度重置调度器负责执行。调度器按批次获取业务配置，逐一调用服务完成配额重置。每轮循环、查询与重置均设有超时控制（循环约 15 秒、查询约 3 秒、重置约 10 秒），避免异常场景下长时间阻塞。重置过程遇到错误会记录并继续下一批，保证整体流程的健壮性。服务层对每条业务配置将其短信与邮件渠道的月度配额写回，维持容量周期的可预测性与一致性。

与限流熔断不同，配额管理侧重容量规划与周期预算控制，建议结合限流熔断页面了解高频访问保护与自我保护机制。

Sources: [quota.go](internal/service/quota/quota.go#L1-L53)

Sources: [quota_monthly_reset_cron.go](internal/service/quota/quota_monthly_reset_cron.go#L1-L69)

## 架构关系与应用链路

```mermaid
graph TD
    A[业务配置与配额规划] --> B[调度器触发月度重置]
    B --> C[服务层构造配额实体]
    C --> D[Repository 判断版本]
    D --> E[V2: 缓存优先]
    D --> F[V1: DAO 落库]
    E --> G[缓存加速查询]
    F --> G
    G --> H[配额状态就绪]
```

配额模型与业务配置的联动，要求在接入管理阶段完成预算编制与渠道绑定；建议阅读接入管理页面了解业务方注册与配置流程。同时在重置过程中出现的异常指标可通过监控体系页面的告警配置进行感知。

Sources: [quota.go](internal/service/quota/quota.go#L1-L53)

Sources: [quota_monthly_reset_cron.go](internal/service/quota/quota_monthly_reset_cron.go#L1-L69)

## 设计要点与扩展建议

- 多渠道独立预算：相同业务方在不同渠道下可采用差异化的容量规划，减少渠道间挤占。
- 可扩展周期策略：当前为月度重置，后续可抽象为更通用的周期策略模型，支持按周或按季度规划。
- 批量与超时治理：批量处理配以细粒度超时控制，是稳定容量治理的关键实践。
- 多级存储与缓存一致性：V2 引入缓存层提升查询性能，建议结合缓存策略页面了解多级缓存与一致性保障。

Sources: [quota_v2.go](internal/repository/quota_v2.go#L1-L25)