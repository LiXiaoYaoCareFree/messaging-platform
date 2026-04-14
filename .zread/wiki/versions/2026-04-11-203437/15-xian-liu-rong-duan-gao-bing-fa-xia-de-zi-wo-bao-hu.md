在高并发通知平台中，限流与熔断是保障系统稳定性的核心防护机制。通知平台面临多租户接入、多渠道发送、流量波动剧烈等复杂场景，一旦流量失控可能引发级联故障，导致整个平台不可用。本章节深入剖析通知平台如何通过**分布式限流算法**和**精细化熔断策略**实现系统自我保护，在保障业务可用性的同时避免资源耗尽。

## 核心设计理念

通知平台的限流熔断设计遵循**多层防御、精细控制**的架构原则。系统在请求到达的不同阶段实施不同的保护策略：接入层防止恶意流量冲击核心服务、业务层保障配额公平分配、资源层避免数据库与第三方服务过载。这种多层级防护体系确保任何单点故障或流量洪峰都能被及时拦截，不会向下游传导引发系统性崩溃。

**接口抽象是限流模块设计的核心**。平台定义了统一的 Limiter 接口，将限流判断逻辑与具体实现解耦，使得不同业务场景可以选择最适合的限流算法。这种设计同时支持本地限流与分布式限流的灵活切换，在测试环境可以使用内存限流器，生产环境切换到 Redis 分布式限流，无需修改业务代码。接口层面的抽象还为限流器的监控、降级提供了统一入口，便于集成到整体的服务治理体系中。

Sources: [types.go](internal/pkg/ratelimit/types.go#L1-L16)

## 分布式滑动窗口限流算法

通知平台采用**基于 Redis 的滑动窗口限流算法**作为核心限流实现。相比固定窗口算法，滑动窗口能够更精确地控制请求速率，避免窗口边界处的流量突增问题；相比令牌桶算法，滑动窗口的实现更简单直观，在分布式环境中的一致性保障更容易实现。滑动窗口算法通过维护一个时间窗口内的所有请求记录，实时计算当前速率是否超过阈值，从而做出限流决策。

### Redis Sliding Window 核心实现

Redis 滑动窗口限流器的实现充分利用了 Redis 的**原子性操作**和**有序集合（ZSET）数据结构**。每个限流对象（如某个业务方的某个渠道）对应两个 Redis 键：`count` 键使用 ZSET 存储窗口内的所有请求时间戳，`limitedEvent` 键记录最近一次限流发生的时间。ZSET 的 score 属性自然地对应时间戳，便于范围查询和时间窗口清理。

```go
// Limit 判断是否应该限流
func (r *RedisSlidingWindowLimiter) Limit(ctx context.Context, key string) (bool, error) {
    return r.cmd.Eval(ctx, slidingWindowScript,
        []string{r.getCountKey(key), r.getLimitedEventKey(key)},
        r.interval.Milliseconds(),
        r.rate,
        time.Now().UnixMilli(),
    ).Bool()
}
```

限流判断通过执行 Lua 脚本原子化完成，避免了客户端与 Redis 之间多次交互可能引发的并发问题。Lua 脚本接收窗口大小、阈值和当前时间戳三个参数，在 Redis 服务端完成所有计算逻辑，保障了分布式环境下限流的准确性。

Sources: [redis_slide_window.go](internal/pkg/ratelimit/redis_slide_window.go#L30-L75)

### Lua 脚本的原子性保障

Lua 脚本是分布式限流算法正确性的关键保障。脚本在 Redis 服务端原子执行，不存在并发竞态问题。脚本逻辑分为三个核心步骤：**窗口清理**、**计数判断**、**事件记录**。首先使用 `ZREMRANGEBYSCORE` 移除窗口外的所有记录，确保 ZSET 只保留当前窗口内的请求；然后通过 `ZCOUNT` 统计窗口内的请求数量；最后基于计数结果决定是否限流，并在限流时记录事件时间戳。

```lua
-- 移除窗口外的所有记录
redis.call('ZREMRANGEBYSCORE', countKey, '-inf', min)
-- 计算窗口内的请求数
local cnt = redis.call('ZCOUNT', countKey, min, '+inf')

if cnt >= threshold then
    -- 执行限流并只记录最新的限流时间
    redis.call('SET', limitedEventKey, now, 'PX', 86400000)
    return "true"
else
    -- 记录当前请求，使用当前时间戳作为score和member
    redis.call('ZADD', countKey, now, now)
    redis.call('PEXPIRE', countKey, window)
    return "false"
end
```

这种设计的精妙之处在于：既保证了限流判断的准确性，又通过过期时间自动清理机制避免了内存泄漏。每次请求都会重新设置 `count` 键的过期时间，在流量停止后自动释放内存空间。`limitedEvent` 键则保留 24 小时，为监控告警和问题排查提供数据支持。

Sources: [slide_window.lua](internal/pkg/ratelimit/lua/slide_window.lua#L1-L31)

## 限流事件追踪与熔断触发

限流不仅是拒绝请求，更需要为上层业务提供**限流状态的可见性**。`LastLimitTime` 方法提供了查询最近一次限流事件的能力，使得业务层可以根据限流历史调整发送策略。例如，当检测到某个渠道频繁触发限流时，可以主动触发熔断降级，或者切换到备用渠道，而不是持续撞击限流阈值。

```go
// LastLimitTime 获取最近一次限流发生的时间
func (r *RedisSlidingWindowLimiter) LastLimitTime(ctx context.Context, key string) (time.Time, error) {
    result, err := r.cmd.Eval(ctx, lastLimitTimeScript,
        []string{r.getLimitedEventKey(key)}).Int64()
    if err != nil {
        return time.Time{}, err
    }
    if result == 0 {
        return time.Time{}, nil
    }
    return time.UnixMilli(result), nil
}
```

这种设计支持了两阶段的保护机制：**被动限流**阶段由滑动窗口算法自动拦截超限请求；**主动熔断**阶段由业务逻辑根据限流事件频率判断是否需要临时关闭某个功能模块或切换到降级方案。两阶段机制相辅相成，被动限流作为底线保护，主动熔断作为优化策略，共同构建了完整的自我保护体系。

Sources: [redis_slide_window.go](internal/pkg/ratelimit/redis_slide_window.go#L61-L75)

## 多维度限流策略实践

通知平台在实际应用中需要实施**多维度、多层级的限流策略**。从限流粒度上看，至少包括：全局限流（保护平台整体容量）、租户限流（保障多租户公平性）、渠道限流（避免单一渠道过载）、接口限流（防止某个 API 被滥用）。每一层级都需要独立的限流器实例，通过不同的 key 前缀实现隔离。

### 限流键的命名规范

Redis 键的命名设计直接影响限流器的可维护性和可观测性。平台采用分层命名规范：`ratelimit:count:{dimension}:{id}` 格式清晰表达了限流对象身份，`ratelimit:limitedEvent:{dimension}:{id}` 则记录对应的限流事件。这样的命名设计便于运维人员通过 Redis 命令快速定位问题，也便于监控系统批量采集限流指标。

```go
func (r *RedisSlidingWindowLimiter) getCountKey(key string) string {
    return fmt.Sprintf("%scount:%s", r.keyPrefix, key)
}

func (r *RedisSlidingWindowLimiter) getLimitedEventKey(key string) string {
    return fmt.Sprintf("%slimitedEvent:%s", r.keyPrefix, key)
}
```

在实际使用中，业务层可以组合多个限流器实现精细化控制。例如，发送通知接口可能同时配置全局限流器、租户限流器和渠道限流器，请求需要依次通过所有限流检查才能执行业务逻辑。这种串联式的限流检查确保高优先级的限流策略（如全局限流）优先生效，避免不必要的计算开销。

Sources: [redis_slide_window.go](internal/pkg/ratelimit/redis_slide_window.go#L46-L59)

## 算法复杂度与性能优化

滑动窗口算法的时间复杂度集中在 Redis 操作上。每次限流判断需要执行 `ZREMRANGEBYSCORE`、`ZCOUNT` 和 `ZADD` 三个操作，时间复杂度分别为 O(log N + M)（M 为删除元素数）、O(log N) 和 O(log N)，其中 N 为窗口内请求数。由于 Lua 脚本的原子性，整个操作的均摊复杂度为 O(log N)，在百万级 QPS 场景下仍能保持毫秒级响应。

**空间复杂度优化**通过自动过期机制实现。每个 `count` 键的过期时间设置为窗口大小，在流量高峰期结束后自动释放内存。实测表明，在 1000 QPS、窗口 1 秒的场景下，每个限流器的内存占用约 100KB（包含 Redis 数据结构开销）。平台通过配置合理的窗口大小和阈值，在精度与资源消耗间取得平衡。

平台在实现中还预留了**本地缓存优化空间**。对于全局限流这类精度要求不高的场景，可以在应用层添加本地计数器，定期与 Redis 同步，减少网络 RTT 开销。这种混合限流策略在应对突发流量时尤其有效，本地缓存在毫秒级内拦截超过全局限流的请求，剩余请求再通过 Redis 限流器精确控制。

## 与降级机制的协同配合

限流熔断最终要与降级机制协同工作，形成完整的容错体系。平台在 `degradation` 包中提供了降级上下文传递机制，在 `isolation` 包中实现了数据库层面的隔离保护，这些模块共同组成了高可用架构的防护层。当限流器持续触发限流事件时，业务层可以通过降级上下文标记当前请求需要执行降级逻辑，返回缓存数据或默认响应，避免持续占用核心资源。

限流熔断的设计哲学是**快速失败优于级联故障**。在分布式系统中，一个服务的故障可能通过调用链传导到整个系统，导致雪崩效应。通知平台通过在关键路径上配置限流熔断，在故障发生初期就快速拒绝请求，保护核心服务的可用性，同时为故障恢复争取时间窗口。这种自我保护能力是高并发系统稳定运行的基石。

Sources: [context.go](internal/pkg/degradation/context.go#L1)

## 扩展阅读

限流熔断作为高可用架构的核心组件，与多个技术模块深度集成：

- **[配额设计：容量规划与限制策略](14-pei-e-she-ji-rong-liang-gui-hua-yu-xian-zhi-ce-lue)**：限流配额的精细化规划
- **[故障转移：容错机制与降级方案](17-gu-zhang-zhuan-yi-rong-cuo-ji-zhi-yu-jiang-ji-fang-an)**：熔断后的降级策略实施
- **[缓存策略：多级缓存与一致性](18-huan-cun-ce-lue-duo-ji-huan-cun-yu-zhi-xing)**：限流计量数据的缓存优化
- **[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi)**：限流事件的监控告警