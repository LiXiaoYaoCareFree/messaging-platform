通知平台在高可用架构设计中集成了节点容灾选择与异步容灾事件处理机制。本机制通过原子计数器实现多节点轮询与全节点遍历，并在下游不可用时通过健康检查、消息暂停/恢复及异步事件传递保证系统可控的流转。

## 节点容灾选择器

容灾切换模块采用原子计数器与全节点遍历的设计保证请求在多节点之间均衡分布并在失败后快速重试。Selector结构体维护一组可用节点与原子计数器，每次调用Invoke方法时对计数器执行加一操作，随后以取模方式计算起始下标并遍历全部节点执行Send分发；若某次Send返回成功则直接返回结果，若遍历完成后所有节点均失败，则返回全部节点遍历失败的错误。该设计保证在一次请求中覆盖所有节点，降低单点失败带来的影响。Sources: [selector.go](internal/demo/failover/selector.go#L14-L24)

 InvokeV1方法提供另一种可选的重试机制：设置固定重试次数上限（maxRetries），每次重试均使用原子计数器递增并取模选择节点，避免无限重试导致资源耗尽。若在限定次数内达到任意节点的成功响应则立即返回，否则返回全部节点遍历失败的错误。该实现侧重于在有限资源内快速尝试，适合对延迟与成功率均有要求的业务场景。Sources: [selector.go](internal/demo/failover/selector.go#L27-L39)

```go
func (s *Selector) Invoke(ctx context.Context, req any) (any, error) {
    start := s.idx.Add(1)
    for i := 0; i < len(s.nodes); i++ {
        idx := (start + int64(i)) % int64(len(s.nodes))
        resp, err := s.nodes[idx].Send(ctx, req)
        if err == nil {
            return resp, nil
        }
    }
    return nil, errors.New("全部节点遍历了一遍,都失败了")
}
```

上述代码展示了原子索引的加一操作与取模循环逻辑，确保每次调用从新的起始节点开始遍历，并在遇到成功响应时立即终止当前遍历。

## 异步容灾事件消费者

ConnPoolEventConsumer通过周期性健康检查实现消费行为的自适应调整，保证在下游数据库不可用时暂停消息拉取以避免错误扩散。消费者在每次Consume循环中调用dbMonitor.Health检查数据库状态，若检测为不健康则获取当前分配的Kafka分区并调用consumer.Pause暂停分区的消息拉取；随后进行默认两秒的等待后调用consumer.Resume恢复分区，使得下一次循环可重新检查健康状态。Sources: [consumer.go](internal/event/failover/consumer.go#L62-L88)

 数据库健康状态恢复后，消费者使用consumer.Poll获取消息，若返回的消息类型为kafka.Message则构建mq.Message结构体并调用processMessage执行SQL与参数处理；处理成功后调用consumer.CommitMessage提交消息偏移量。若Poll返回nil则无可用消息并退出当前循环；若返回kafka.Error则将该错误返回至上层循环。Sources: [consumer.go](internal/event/failover/consumer.go#L90-L126)

 processMessage将消息内容反序列化为ConnPoolEvent结构体，提取其中的SQL与Args字段并在数据库连接池上执行ExecContext；执行成功后返回nil以便进入消息提交环节。Sources: [consumer.go](internal/event/failover/consumer.go#L129-L147)

```go
func (c *ConnPoolEventConsumer) Consume(ctx context.Context) error {
    // 检查数据库健康状态
    if !c.dbMonitor.Health() {
        assigned, err := c.consumer.Assignment()
        if err != nil {
            return fmt.Errorf("获取消费者已分配分区失败: %w", err)
        }
        if len(assigned) > 0 {
            if err := c.consumer.Pause(assigned); err != nil {
                return fmt.Errorf("暂停分区失败: %w", err)
            }
            time.Sleep(defaultSleepTime)
            if err := c.consumer.Resume(assigned); err != nil {
                return fmt.Errorf("恢复分区失败: %w", err)
            }
        }
        return nil
    }
    // 数据库健康时进行消息拉取与处理
    ev := c.consumer.Poll(poll)
    // ... 消息处理与提交
}
```

上述实现通过健康检查前置判断、暂停与恢复分区以及消息提交的严格流程确保了在下游能力不满足时系统不会盲目重试而进一步放大影响。

## 异步容灾事件生产者

Producer负责将容灾事件安全地写入Kafka的FailoverTopic主题。Produce方法将ConnPoolEvent序列化后构建kafka.Message，使用PartitionAny指明分区由Kafka自动选择，并通过producer.Produce发送消息到deliveryChan。方法通过select监听上下文取消与消息发送完成事件，若发送成功则返回nil；若发送失败则返回包含详细错误信息的error。由此实现异步事件发送的能力，支撑容灾事件的持续记录与后续处理。Sources: [producer.go](internal/event/failover/producer.go#L33-L62)

```go
func (p *Producer) Produce(ctx context.Context, evt ConnPoolEvent) error {
    evtStr, err := json.Marshal(evt)
    if err != nil {
        return fmt.Errorf("序列化topic的消息失败 %w", err)
    }
    topic := FailoverTopic
    deliveryChan := make(chan kafka.Event)
    err = p.producer.Produce(&kafka.Message{
        TopicPartition: kafka.TopicPartition{
            Topic:     &topic,
            Partition: kafka.PartitionAny,
        },
        Value: evtStr,
    }, deliveryChan)
    if err != nil {
        return fmt.Errorf("发送消息到Kafka失败: %w", err)
    }
    select {
    case <-ctx.Done():
        return ctx.Err()
    case e := <-deliveryChan:
        m, _ := e.(*kafka.Message)
        if m.TopicPartition.Error != nil {
            return fmt.Errorf("消息发送失败: %w", m.TopicPartition.Error)
        }
    }
    return nil
}
```

该实现确保容灾事件的持久化与有序传递，为后续的消费与恢复提供稳定数据源。

## 降级标记传播

系统通过上下文传播降级标记实现细粒度的降级控制。WithDegradation函数将true值存入context的degradationKey键中，返回携带该标记的新上下文；IsDegraded函数检查上下文中是否存在该标记并返回布尔结果。该机制允许在请求链路上传递降级状态，便于各模块根据当前是否处于降级状态进行差异化处理。Sources: [context.go](internal/pkg/degradation/context.go#L7-L13)

```go
func WithDegradation(ctx context.Context) context.Context {
    return context.WithValue(ctx, degradationKey{}, true)
}

func IsDegraded(ctx context.Context) bool {
    return ctx.Value(degradationKey{}) == true
}
```

通过在上下文中传递降级标记，系统可实现从接入层到深层模块的一致降级策略，避免在错误恢复前执行不必要的昂贵操作。

## 设计要点与边界分析

| 设计维度 | 选择器实现 | 事件消费者 | 降级标记 |
|---------|-----------|-----------|---------|
| 核心职责 | 多节点轮询与全节点遍历重试 | 下游健康检查驱动的消费暂停与恢复 | 上下文级别的降级状态传播 |
| 触发机制 | 请求到达时立即执行原子计数器加一与遍历 | 周期性健康检查前置判断 | 调用链显示设置WithDegradation |
| 失败策略 | 遍历全节点后返回错误，避免无限重试 | 不健康时暂停分区并等待固定时长后恢复 | 标记存在时各模块可走降级路径 |
| 状态管理 | 原子计数器维护起始索引 | 消费者分区分配状态与健康状态记录 | 上下文携带布尔值键值对 |

通过上述机制的组合，系统实现了从节点级容灾到消息队列消费控制再到降级标记传播的多层防护，确保在部分组件不可用时系统整体仍能提供可控的处理能力并快速恢复正常流转。