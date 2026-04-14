通知平台的调度模式是整个发送流程的核心控制机制，它决定了通知消息何时被投递到用户端。本文档深入解析平台支持的多种调度模式，重点剖析**立即发送**与**定时发送**两大核心模式的实现原理、应用场景与设计权衡，帮助开发者理解如何根据业务需求选择合适的调度策略。

## 调度模式概览

通知平台抽象出五种调度模式，通过统一的 `SendStrategyType` 类型定义，覆盖从实时响应到时间窗口约束的各类业务场景。这种抽象设计将时间维度的控制逻辑从业务流程中分离出来，使得调度策略可以灵活组合、独立演进。

| 调度模式 | 类型标识 | 核心特征 | 典型场景 |
|---------|---------|---------|---------|
| **立即发送** | IMMEDIATE | 最小延迟，实时投递 | 验证码、告警通知、订单确认 |
| **延迟发送** | DELAYED | 固定时长延迟 | 支付超时提醒、新用户引导 |
| **定时发送** | SCHEDULED | 精确时间点触发 | 营销活动、生日祝福、定期报告 |
| **时间窗口** | TIME_WINDOW | 时间区间内送达 | 运营推送、用户触达时段控制 |
| **截止期限** | DEADLINE | 最终期限约束 | 订单取消通知、优惠到期提醒 |

Sources: [send_notification.go](internal/domain/send_notification.go#L8-L19)

### 策略配置模型

所有调度模式通过 `SendStrategyConfig` 结构体统一配置，这种设计巧妙地使用一个结构体承载多种策略的参数需求，既保持了 API 的简洁性，又避免了类型膨胀。配置结构体的核心在于：不同的 `Type` 值决定哪些字段生效，通过 `Validate()` 方法确保参数的合法性。

```go
type SendStrategyConfig struct {
    Type          SendStrategyType  // 策略类型选择器
    Delay         time.Duration     // DELAYED 模式的延迟时长
    ScheduledTime time.Time         // SCHEDULED 模式的预定时间
    StartTime     time.Time         // TIME_WINDOW 窗口起始
    EndTime       time.Time         // TIME_WINDOW/DEADLINE 结束时间
    DeadlineTime  time.Time         // DEADLINE 模式的截止时间
}
```

这种**可变字段配置模式**在 Go 语言中极具实用价值——既避免了接口膨胀，又通过运行时校验保证类型安全。值得注意的是，配置字段在不同策略下语义可能转化：`EndTime` 在 TIME_WINDOW 模式下表示窗口终点，在 DEADLINE 模式下则作为最终约束。

Sources: [send_notification.go](internal/domain/send_notification.go#L21-L30)

## 立即发送模式

立即发送模式是最基本、最常用的调度策略，它追求最小化延迟，确保通知消息在提交后立刻进入发送流程。这种模式适用于对实时性要求极高的业务场景，其核心设计理念是**简化时间窗口计算**，避免不必要的等待与调度开销。

### 时间窗口计算逻辑

立即发送模式的 `SendTimeWindow()` 方法实现最为直接：最早发送时间为当前时刻 `time.Now()`，最晚发送时间默认设置为 30 分钟后。这个看似简单的 30 分钟窗口背后蕴含着深层的容错考虑——如果系统出现瞬时故障或渠道拥塞，通知仍有一个合理的缓冲期完成投递，而非立即失败。

```go
case SendStrategyImmediate:
    now := time.Now()
    const defaultEndDuration = 30 * time.Minute
    return now, now.Add(defaultEndDuration)
```

**设计精髓**：立即发送并不等于"必须在此刻完成"，而是在"当前时刻可以开始发送，并在容忍窗口内完成"的语义约束下工作。这种设计平衡了实时性与可靠性——业务方得到快速响应，而系统在遇到局部压力时有弹性空间。

Sources: [send_notification.go](internal/domain/send_notification.go#L35-L39)

### 参数校验机制

立即发送模式的 `Validate()` 方法直接返回 `nil`，无需任何额外参数校验。这是五个策略中唯一零校验的模式，体现了其"开箱即用"的设计哲学——只要声明为 IMMEDIATE 类型，系统就承担起立即投递的责任。

```go
case SendStrategyImmediate:
    return nil
```

这种极简的校验逻辑并非疏忽，而是刻意为之的架构选择：立即发送作为默认策略，应该在所有场景下都可用，避免因配置错误导致通知发送失败。系统的容错设计将责任从调用方转移到实现方，让服务提供者保证基本功能的稳定性。

Sources: [send_notification.go](internal/domain/send_notification.go#L66-L68)

### 实现架构分析

立即发送模式在架构层面的实现依赖于两个核心组件：**发送策略接口**与**调度器协作**。策略接口定义了发送行为的标准契约，而调度器负责将策略配置转化为实际的执行动作。

```
┌─────────────┐       ┌──────────────────┐       ┌─────────────┐
│ 业务请求    │──────▶│ SendStrategy     │──────▶│ Scheduler   │
│ (IMMEDIATE) │       │ (策略解析)        │       │ (任务调度)  │
└─────────────┘       └──────────────────┘       └─────────────┘
                              │                        │
                              ▼                        ▼
                      ┌──────────────────┐     ┌──────────────┐
                      │ 时间窗口计算      │     │ 消息队列投递  │
                      │ [now, now+30m]   │     │ (立即执行)    │
                      └──────────────────┘     └──────────────┘
```

策略模块位于 `internal/service/sendstrategy/` 目录，其中 `immediate.go` 实现了立即发送的具体逻辑。调度器模块在 `internal/service/scheduler/` 中，负责统筹所有策略的执行时机。两者通过领域事件驱动协作，实现了解耦的发送流程。

Sources: [send_notification.go](internal/domain/send_notification.go#L33-L39)

## 定时发送模式

定时发送模式在分布式系统中是一个看似简单、实则复杂的问题。用户期望在精确的时间点收到通知，但后端系统需要在时间精度、资源消耗、容错能力之间找到平衡。通知平台通过**时间窗口容错机制**解决了这一矛盾。

### 时间窗口的容错设计

定时发送的时间窗口计算引入了 3 秒的时间容忍度（`scheduledTimeTolerance`），这是一个关键的架构决策：

```go
case SendStrategyScheduled:
    // 无法精确控制，所以允许一些误差
    const scheduledTimeTolerance = 3 * time.Second
    return e.ScheduledTime.Add(-scheduledTimeTolerance), e.ScheduledTime
```

**为什么需要容错？** 在分布式环境中，存在诸多不可控因素：
- **时钟同步误差**：不同服务器的时间可能有毫秒级偏差
- **网络传输延迟**：从调度决策到实际发送存在处理时延
- **任务调度开销**：定时任务轮询、队列投递都有固有开销
- **系统负载波动**：高并发时任务执行可能被延后

**3 秒容忍度的设计哲学**：提前 3 秒开始尝试发送，最晚在预定时间完成。这种"提前量"策略既保证了用户体验（通知按时到达），又给系统留出了足够的执行弹性。在实践中，这个值需要结合系统的调度精度、监控指标进行调整。

Sources: [send_notification.go](internal/domain/send_notification.go#L45-L50)

### 参数校验的刚性约束

定时发送模式的校验逻辑体现了对"未来性"和"确定性"的严格要求：

```go
case SendStrategyScheduled:
    if e.ScheduledTime.IsZero() || e.ScheduledTime.Before(time.Now()) {
        return fmt.Errorf("%w: 定时发送策略需要指定未来的发送时间", errs.ErrInvalidParameter)
    }
```

校验规则明确禁止两类错误配置：
1. **零值时间**（`IsZero()`）：防止未初始化的时间字段被误用
2. **过去时间**（`Before(time.Now())`）：避免注册无法执行的定时任务

这种**快速失败**策略在 API 设计中至关重要——在请求入口处拒绝无效配置，比在后台任务失败后再处理更高效、更透明。错误信息明确指出问题所在，降低了接入方的调试成本。

Sources: [send_notification.go](internal/domain/send_notification.go#L73-L76)

### 调度器协作机制

定时发送的实现需要跨组件协作。调度器作为核心协调者，将时间约束转化为可执行的任务计划。完整的调度架构包括三个关键环节：

```
 ┌──────────────────────────────────────────────────────────────┐
 │                定时发送完整调度流程                             │
 └──────────────────────────────────────────────────────────────┘
        │
        ▼
   ┌─────────────┐      参数校验通过
   │ 接收请求    │──────────────────────▶ 存储到持久化层
   │ (预定时间)   │                        (notification 表)
   └─────────────┘                              │
                                                 ▼
                                          ┌─────────────┐
   ┌─────────────┐                        │ 调度器轮询  │
   │ Cron 定时   │◀───────────────────────│ (sharding)  │
   │ 任务触发    │   扫描即将到期的任务     └─────────────┘
   └─────────────┘                              │
        │                                       ▼
        │                              ┌────────────────┐
        │                              │ 时间窗口判断   │
        │                              │ [T-3s, T]      │
        │                              └────────────────┘
        │                                      │
        ▼                                      ▼
   ┌─────────────┐                      ┌──────────┐
   │ 投递到      │─────────────────────▶│ Sender   │
   │ 发送队列    │                      │ 执行投递 │
   └─────────────┘                      └──────────┘
```

这个流程展示了定时发送如何在分库分表的环境下高效运行。调度器源码位于 `internal/service/scheduler/`，实现了分片调度逻辑以应对海量定时任务。存储层的分表设计确保了定时任务的查询性能——详见 [分库分表实践：设计与实现](22-fen-ku-fen-biao-shi-jian-she-ji-yu-shi-xian)。

Sources: [send_notification.go](internal/domain/send_notification.go#L45-L50)

## 模式对比与选型指南

不同的调度模式反映了系统在时间维度上不同的承诺与权衡。理解这些差异，是正确选择调度策略的前提。

### 核心差异对比

| 维度 | 立即发送 | 定时发送 |
|------|---------|---------|
| **时间保证** | 30 分钟内送达窗口 | 精确到秒级的时间点（±3秒） |
| **参数要求** | 无额外配置 | 必须指定未来时间点 |
| **资源消耗** | 即时消耗，易限流 | 可分散到低峰期，削峰填谷 |
| **失败处理** | 立即重试或降级 | 等待窗口内重试，超时告警 |
| **监控指标** | 发送延迟、成功率 | 调度延迟、时间精度偏差 |
| **设计目标** | 最小化响应延迟 | 精确控制送达时间 |

### 选型决策树

当业务场景涉及时间维度的复杂约束时，可以遵循以下决策路径选择合适的调度模式：

```
何时发送通知？
    │
    ├─ 需要立即发送
    │     └─ 立即发送模式 (IMMEDIATE)
    │
    ├─ 固定时长后发送
    │     └─ 延迟发送模式 (DELAYED)
    │
    ├─ 指定时间点发送
    │     └─ 定时发送模式 (SCHEDULED)
    │
    ├─ 时间区间内送达
    │     ├─ 只约束截止时间 ─▶ 截止期限模式 (DEADLINE)
    │     └─ 约束开始和结束 ─▶ 时间窗口模式 (TIME_WINDOW)
```

**实际案例解析**：
- **验证码通知** → 立即发送，实时性是核心诉求
- **订单支付倒计时提醒** → 延迟发送 15 分钟后触发
- **双十一促销推送** → 定时发送，精确控制在 00:00:00 投递
- **用户流失召回推送** → 时间窗口，限制在上午 10 点至晚上 9 点间发送

Sources: [send_notification.go](internal/domain/send_notification.go#L21-L97)

## 时间窗口抽象方法论

通知平台在调度模式设计中采用了一个统一的时间窗口抽象：无论哪种策略，最终都通过 `SendTimeWindow()` 计算出 `[最早发送时间, 最晚发送时间]` 的二元组。这种抽象为下游的调度器、执行器提供了统一的接口契约。

### 统一接口的架构价值

```go
// SendTimeWindow 计算最早发送时间和最晚发送时间
func (e SendStrategyConfig) SendTimeWindow() (stime, etime time.Time)
```

这种方法的设计优势在于：
1. **下游简化**：调度器和执行器只需关注"是否在窗口内"，无需理解各种策略的复杂逻辑
2. **可测试性**：时间窗口计算逻辑集中在领域模型中，便于单元测试
3. **扩展性**：新增调度策略只需实现 `SendTimeWindow()` 方法，无需修改下游调用链

**架构模式启示**：在分布式系统中，将复杂的业务规则转化为简单的数据契约（如时间窗口），是降低系统复杂度的有效手段。上游承担规则复杂度，下游享受契约简洁性。

### 窗口边界语义

不同策略的时间窗口语义需要明确理解，避免误用：

| 策略类型 | 最早发送时间 | 最晚发送时间 | 语义解读 |
|---------|-------------|-------------|---------|
| IMMEDIATE | 当前时刻 | 当前时刻 + 30 分钟 | 立即可以发送，容忍 30 分钟的故障恢复窗口 |
| SCHEDULED | 预定时间 - 3 秒 | 预定时间 | 提前开始尝试，确保在精确时间点完成 |
| DELAYED | 当前时刻 | 当前时刻 + 延迟时长 | 在延迟期内随时可以发送 |
| TIME_WINDOW | 开始时间 | 结束时间 | 严格限定在窗口内发送 |
| DEADLINE | 当前时刻 | 截止时间 | 截止前可以随时发送，逾期作废 |

**关键洞察**：最早时间和最晚时间的间隔反映了系统对该策略的**容错空间**。立即发送给出 30 分钟容错，定时发送只有 3 秒容错，这种差异源于业务对时间精度的不同要求。

Sources: [send_notification.go](internal/domain/send_notification.go#L32-L57)

## 实现细节与最佳实践

深入理解调度模式的实现细节，有助于在实际开发中正确使用这些能力，并在遇到问题时快速定位。

### 策略枚举的演进性设计

`SendStrategyType` 定义为字符串类型而非整型，这是一个深思熟虑的设计选择：

```go
type SendStrategyType string

const (
    SendStrategyImmediate  SendStrategyType = "IMMEDIATE"
    SendStrategyDelayed    SendStrategyType = "DELAYED"
    SendStrategyScheduled  SendStrategyType = "SCHEDULED"
    SendStrategyTimeWindow SendStrategyType = "TIME_WINDOW"
    SendStrategyDeadline   SendStrategyType = "DEADLINE"
)
```

**字符串类型的优势**：
1. **可读性**：在日志、监控、调试中直接呈现语义，无需查找枚举映射表
2. **兼容性**：JSON 序列化后对前端友好，API 文档更加清晰
3. **扩展性**：新增策略无需修改数据库字段类型，保持向后兼容
4. **防错性**：避免整型枚举在不同系统间的值映射错误

这种设计在微服务架构中尤为重要——当多个服务共享这些枚举值时，字符串的语义明确性大幅降低了集成成本。

Sources: [send_notification.go](internal/domain/send_notification.go#L8-L19)

### 校验方法的防御性边界

`Validate()` 方法采用了**穷举式 switch-case**，每个分支都有明确的错误处理：

```go
func (e SendStrategyConfig) Validate() error {
    switch e.Type {
    case SendStrategyImmediate:
        return nil
    case SendStrategyDelayed:
        if e.Delay <= 0 {
            return fmt.Errorf("%w: 延迟发送策略需要指定正数的延迟秒数", errs.ErrInvalidParameter)
        }
    // ... 其他策略的校验
    }
    return nil  // 兜底逻辑
}
```

**防御性编程要点**：
1. **错误包装**：使用 `%w` 格式化动词包装底层错误 `errs.ErrInvalidParameter`，保留错误链供上层判断
2. **语义化消息**：错误信息明确指出"需要什么"，而非"缺少什么"，帮助调用方快速修正
3. **零值检查**：在时间类型字段上使用 `IsZero()` 而非 `== nil`，符合 Go 语言时间类型的惯用法

**最佳实践建议**：在实际项目中，可以进一步将校验逻辑提取为独立的方法，如 `validateDelayed()`，使代码结构更清晰、更易于测试。

Sources: [send_notification.go](internal/domain/send_notification.go#L59-L84)

### 调度器与发送策略的协作

调度模式的实际运行依赖于两个层次的协作：**策略层**负责时间窗口计算与参数校验，**调度层**负责任务调度与执行触发。在 `internal/service/` 目录下，`sendstrategy/` 和 `scheduler/` 两个模块共同支撑了完整的调度流程。

```
internal/service/
├── sendstrategy/         # 发送策略抽象层
│   ├── types.go         # 策略接口定义
│   ├── immediate.go     # 立即发送实现
│   ├── default.go       # 默认策略实现
│   └── mocks/           # 测试替身
└── scheduler/           # 任务调度执行层
    ├── scheduler.go     # 调度器核心逻辑
    └── sharding_scheduler.go  # 分片调度实现
```

调度层的分片设计使得定时任务可以在多个节点间均衡分配，避免单点压力。这部分的深入讨论留待 [服务治理：注册发现与负载均衡](16-fu-wu-zhi-li-zhu-ce-fa-xian-yu-fu-zai-jun-heng) 和 [分库分表实践：设计与实现](22-fen-ku-fen-biao-shi-jian-she-ji-yu-shi-xian) 章节。

Sources: [send_notification.go](internal/domain/send_notification.go#L1-L97)

## 从理论到实践

调度模式的设计理论需要在实际业务场景中验证其有效性。以下是一些典型应用案例与经验总结。

### 场景一：验证码立即发送

验证码通知是立即发送模式最典型的应用场景。用户在登录、注册、支付等关键流程中，期望在秒级内收到验证码，这是用户体验的基本诉求。

**接口调用示例**：
```go
config := SendStrategyConfig{
    Type: SendStrategyImmediate,
    // 无需其他参数
}
```

**实际执行流程**：
1. API 接收请求后立即计算发送窗口：`[now, now + 30m]`
2. 消息写入发送队列，调度器立即拉取执行
3. 若渠道故障，在 30 分钟窗口内持续重试
4. 超过窗口仍未成功则标记为失败，触发告警

**关键指标**：立即发送模式的监控重点在于 **P99 延迟** 和 **5 分钟送达率**。前者反映系统的响应速度，后者衡量基础可靠性。

Sources: [send_notification.go](internal/domain/send_notification.go#L35-L39)

### 场景二：营销活动定时推送

双十一 00:00 的促销推送是定时发送的典型场景。这类通知要求在精确的时间点触达用户，早一分或晚一分都会影响商业效果。

**接口调用示例**：
```go
scheduledTime := time.Date(2024, 11, 11, 0, 0, 0, 0, time.Local)
config := SendStrategyConfig{
    Type:          SendStrategyScheduled,
    ScheduledTime: scheduledTime,
}
```

**调度执行细节**：
1. 请求在活动前几天提交，存储到持久化层
2. 调度器日夜轮询，扫描即将到期的任务
3. 在 23:59:57 时开始拉取任务，投递到发送队列
4. Sender 在 00:00:00 时批量执行投递

**容错应对策略**：定时发送模式在并发压力大时，可能因为队列积压导致延迟。系统需要监控 **调度延迟指标**（实际发送时间 - 预定时间），当延迟超过 1 秒时触发告警，必要时启动备用发送通道。

Sources: [send_notification.go](internal/domain/send_notification.go#L45-L50)

## 延伸阅读

调度模式作为通知发送的执行起点，与多个架构模块深度耦合。深入掌握这些关联模块，方能构建完整的系统视野。

- **[批量发送：性能优化与资源控制](11-pi-liang-fa-song-xing-neng-you-hua-yu-zi-yuan-kong-zhi)**：定时发送常用于批量营销，需要理解批量发送的资源控制机制
- **[异步处理：消息队列与削峰填谷](20-yi-bu-chu-li-xiao-xi-dui-lie-yu-xue-feng-tian-gu)**：调度器依赖消息队列解耦任务提交与执行，理解队列模式有助于优化调度性能
- **[限流熔断：高并发下的自我保护](15-xian-liu-rong-duan-gao-bing-fa-xia-de-zi-wo-bao-hu)**：立即发送模式可能在流量洪峰时触发限流，需要合理的降级策略
- **[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi)**：调度延迟、时间精度偏差等指标需要完善的监控体系支撑

通知平台的调度模式设计体现了分布式系统中**时间维度控制**的最佳实践：通过统一的时间窗口抽象简化下游逻辑，通过合理的容错设计平衡精度与可靠性，通过清晰的策略分离满足多样化的业务需求。这些设计思想不仅适用于通知场景，也可推广到其他需要时间调度的分布式服务中。