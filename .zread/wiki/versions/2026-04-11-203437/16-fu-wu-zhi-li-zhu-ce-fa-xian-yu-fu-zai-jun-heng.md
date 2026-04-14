在分布式微服务架构中，服务治理是保障系统稳定性的基石，而服务注册发现与负载均衡则是服务治理的核心能力。本页面深入解析通知平台如何通过 etcd 构建可靠的注册中心，实现服务实例的动态发现与智能负载均衡，支撑亿级流量下的高可用服务调用。

## 服务注册发现的核心价值

传统的硬编码服务地址方式在面对动态扩缩容、故障转移等场景时显得力不从心，服务注册发现机制通过引入中心化的注册中心，让服务提供者自主注册、服务消费者动态发现，构建起灵活可控的服务拓扑。在通知平台的架构设计中，注册中心不仅承载基础的服务发现能力，还与 gRPC 框架深度集成，实现客户端负载均衡、服务分组、权重路由等高级特性。

## 架构设计：三层抽象模型

通知平台的服务治理采用分层抽象的设计思路，从底层存储到上层应用逐步构建稳定的注册发现体系。整个架构分为三层：**存储层**（etcd 集群）提供可靠的分布式键值存储能力，**注册中心层**封装服务注册、发现、监听的核心逻辑，**应用层**通过 gRPC Resolver 机制将服务发现与负载均衡透明地融入 RPC 调用链路。

```mermaid
graph TB
    subgraph 应用层
        A[Notification Service] --> B[gRPC Client]
        B --> C[Resolver]
        C --> D[Load Balancer]
    end
    
    subgraph 注册中心层
        E[Registry Interface]
        F[Etcd Registry]
        G[Multiple Registry]
    end
    
    subgraph 存储层
        H[etcd Cluster]
    end
    
    D --> E
    E --> F
    E --> G
    F --> H
    G --> H
    
    style A fill:#e1f5ff
    style D fill:#fff4e1
    style H fill:#ffe1e1
```

这种分层设计的优势在于：应用层无需感知底层实现细节，注册中心层可以灵活替换存储后端，存储层专注于数据一致性和高可用保证。当业务规模增长需要切换注册中心实现时，只需替换中间层实现，无需改动应用代码。

Sources: [types.go](internal/pkg/registry/types.go#L1-L46), [registry.go](internal/pkg/registry/etcd/registry.go#L1-L120)

## 注册中心接口设计：抽象与实现的分离

平台通过精心设计的接口定义，将服务注册、注销、发现、订阅等核心能力抽象为统一的契约。`Registry` 接口定义了注册中心的基本行为规范，`ServiceInstance` 结构封装了服务实例的完整元数据，这种设计让不同的注册中心实现可以无缝切换。

```go
type Registry interface {
    Register(ctx context.Context, si ServiceInstance) error
    UnRegister(ctx context.Context, si ServiceInstance) error
    ListServices(ctx context.Context, name string) ([]ServiceInstance, error)
    Subscribe(name string) <-chan Event
    io.Closer
}

type ServiceInstance struct {
    Name        string  // 服务名称
    Address     string  // 服务地址
    ReadWeight  int32   // 读权重
    WriteWeight int32   // 写权重
    Group       string  // 服务分组
}
```

接口设计体现了三个关键考量：**上下文传递**（支持超时控制和请求取消）、**事件订阅**（实时感知服务变更）、**权重与分组**（支持精细化的流量控制）。权重字段的设计尤为巧妙，为后续的负载均衡策略提供了丰富的元数据支持，可以根据机器性能、地理位置等因素动态调整流量分配。

Sources: [types.go](internal/pkg/registry/types.go#L6-L46)

## etcd 实现：基于 Lease 的服务保活机制

etcd 作为注册中心的实现核心在于利用其 Lease（租约）机制实现服务健康检测。服务实例注册时绑定 Lease，通过不定时续约证明自身存活，一旦服务崩溃或网络分区导致续约失败，Lease 自动过期，对应的服务注册信息随之删除，确保注册中心的数据始终反映真实的服务拓扑。

```go
func (r *Registry) Register(ctx context.Context, si registry.ServiceInstance) error {
    val, err := json.Marshal(si)
    if err != nil {
        return err
    }
    // 使用 Lease 机制，服务断开后自动过期删除
    _, err = r.client.Put(ctx, r.instanceKey(si),
        string(val), clientv3.WithLease(r.sess.Lease()))
    return err
}
```

服务实例在 etcd 中的存储路径遵循 `/notification/{serviceName}/{address}` 的命名规范，层级化的 Key 设计使得服务列表查询可以通过前缀匹配高效完成。当查询某个服务的所有实例时，只需以服务名称为前缀执行 Get 操作即可批量获取。

Sources: [registry.go](internal/pkg/registry/etcd/registry.go#L35-L67)

## 服务订阅：实时感知服务拓扑变更

注册中心的订阅机制让服务消费者能够实时感知服务提供者的变化，而非依赖定时轮询的低效方式。通过 etcd 的 Watch API，客户端可持续监听某个服务目录下的所有变更事件，当新实例注册或旧实例下线时，立即收到通知并更新本地服务列表。

```go
func (r *Registry) Subscribe(name string) <-chan registry.Event {
    ctx, cancel := context.WithCancel(context.Background())
    ctx = clientv3.WithRequireLeader(ctx)
    
    r.mutex.Lock()
    r.watchCancel = append(r.watchCancel, cancel)
    r.mutex.Unlock()
    
    ch := r.client.Watch(ctx, r.serviceKey(name), clientv3.WithPrefix())
    res := make(chan registry.Event)
    
    go func() {
        for {
            select {
            case resp := <-ch:
                for _, event := range resp.Events {
                    res <- registry.Event{
                        Type: typesMap[event.Type],
                    }
                }
            case <-ctx.Done():
                return
            }
        }
    }()
    return res
}
```

事件类型映射将 etcd 底层的 PUT/DELETE 事件转化为平台内部的 Add/Delete 事件，形成统一的事件模型。订阅模式的引入大幅降低了服务发现的延迟，通常可以在毫秒级别感知到服务变更，为快速故障转移奠定基础。

Sources: [registry.go](internal/pkg/registry/etcd/registry.go#L79-L116)

## gRPC 集成：透明的负载均衡

通知平台采用 gRPC 框架构建服务间通信，通过自定义 Resolver 将注册中心与负载均衡机制透明集成到 RPC 调用链路中。客户端在初始化时配置 Resolver，后续的所有 RPC 调用都会自动通过注册中心获取可用服务实例，并根据配置的负载均衡策略选择最优实例发起调用。

```go
func InitGrpc(noserver *grpcapi.NotificationServer, etcdClient *eetcd.Component) *egrpc.Component {
    // 构建注册中心实例
    reg := registry.Load("").Build(registry.WithClientEtcd(etcdClient))
    
    // 注册全局 Resolver，将 "etcd" scheme 与注册中心关联
    resolver.Register("etcd", reg)
    
    // 创建 gRPC Server，配置拦截器链
    server := egrpc.Load("server.grpc").Build(
        egrpc.WithUnaryInterceptor(
            metricsInterceptor, 
            logInterceptor, 
            traceInterceptor, 
            jwtinterceter.JwtAuthInterceptor(),
        ),
    )
    
    notificationv1.RegisterNotificationServiceServer(server.Server, noserver)
    return server
}
```

这种集成方式的优雅之处在于，业务代码无需感知服务发现的细节，只需按照标准的 gRPC 客户端方式调用，Resolver 会自动处理服务发现、负载均衡、连接管理等复杂逻辑。当目标地址使用 `etcd://service-name` 格式时，gRPC 框架会自动调用已注册的 Resolver 进行服务解析。

Sources: [grpc.go](internal/ioc/grpc.go#L18-L48)

## 多注册中心架构：高可用保障的进阶设计

在金融级生产系统中，单一注册中心可能成为系统的单点故障源。通知平台在 demo 模块中探索了多注册中心架构，通过主备切换或并行注册的方式，即使某个注册中心集群完全不可用，也能保证服务发现的连续性。

```go
type MultipleRegistry struct {
    registries []Registry
    main       RegistryStatus  // 主注册中心
    back       RegistryStatus  // 备注册中心
}

// 优先从主注册中心查询，失败时切换到备注册中心
func (m *MultipleRegistry) ResolveV1(ctx context.Context, svcName string) ([]Service, error) {
    if m.main.active.Load() {
        return m.main.r.Resolve(ctx, svcName)
    }
    return m.back.r.Resolve(ctx, svcName)
}

// 并行查询所有注册中心，任意一个成功即可
func (m *MultipleRegistry) Resolve(ctx context.Context, svcName string) ([]Service, error) {
    for _, r := range m.registries {
        svcs, err := r.Resolve(ctx, svcName)
        if err == nil {
            return svcs, nil
        }
    }
    return nil, errors.New("所有注册中心都失败了")
}
```

两种容错策略各有适用场景：**主备模式**适合对一致性要求较高的场景，确保服务列表来自同一数据源；**并行查询模式**适合对可用性要求极高的场景，即使部分注册中心异常也能快速返回结果。实际生产中可以根据业务特性选择合适的策略组合。

Sources: [multiple_registry.go](internal/demo/registry/multiple_registry.go#L1-L63)

## 负载均衡策略与权重控制

通知平台的服务实例元数据中设计了 `ReadWeight` 和 `WriteWeight` 两个字段，为精细化流量控制预留了空间。通过调整权重值，可以实现基于机器性能的流量分配、灰度发布时的流量切换、读写分离等高级特性。

| 权重字段 | 作用场景 | 典型配置策略 |
|---------|---------|-------------|
| ReadWeight | 读请求流量分配 | 根据机器CPU核数和内存容量线性设置 |
| WriteWeight | 写请求流量分配 | 根据数据库连接池大小和磁盘IO能力配置 |
| Group | 服务分组隔离 | 按业务域、机房位置或灰度版本划分 |

当服务实例机器配置差异较大时，高配机器可以设置更高的权重值，承担更多流量；低配机器降低权重，避免过载。这种权重机制相比于简单的轮询或随机策略，更能充分利用异构集群的资源，提升整体吞吐量。

Sources: [types.go](internal/pkg/registry/types.go#L25-L31)

## 注册发现的生命周期管理

服务实例从启动到关闭的整个生命周期中，与注册中心的交互遵循明确的状态流转。启动阶段先建立 Lease 会话，再注册服务实例；运行期间通过心跳续约保持会话存活；关闭阶段主动注销服务实例并关闭会话，避免服务下线后的无效连接尝试。

```mermaid
sequenceDiagram
    participant S as Service Instance
    participant R as Registry
    participant E as etcd Cluster
    
    Note over S,E: 启动阶段
    S->>R: NewRegistry()
    R->>E: 创建 Lease Session
    E-->>R: Session + Lease ID
    S->>R: Register(instance)
    R->>E: PUT /notification/svc/addr (with Lease)
    
    Note over S,E: 运行阶段
    loop 心跳续约
        E->>E: 自动续约 Lease
    end
    
    S->>R: Subscribe(serviceName)
    R->>E: Watch /notification/svc/
    E-->>R: 变更事件通知
    
    Note over S,E: 关闭阶段
    S->>R: UnRegister(instance)
    R->>E: DELETE /notification/svc/addr
    S->>R: Close()
    R->>E: 关闭 Session
```

这种生命周期管理确保了注册中心数据的准确性，避免了"幽灵实例"（已下线但仍被注册）和"漏注册实例"（已上线但未注册）的问题。实际部署中，服务还需要处理优雅关闭的场景，确保在接收到 SIGTERM 信号后，先完成进行中的请求，再执行注销操作，避免正在处理的请求因连接中断而失败。

Sources: [registry.go](internal/pkg/registry/etcd/registry.go#L35-L55), [registry.go](internal/pkg/registry/etcd/registry.go#L118-L120)

## 配置与初始化：IoC 容器的集成

通知平台采用依赖注入的方式管理注册中心组件的生命周期，通过 IoC 容器统一初始化 etcd 客户端和注册中心实例。配置文件中定义 etcd 连接参数、超时时间、认证信息等，IoC 容器负责按需创建并注入到依赖组件中。

注册中心的初始化流程在应用启动早期完成，先建立与 etcd 集群的连接，检测连通性；然后创建 Lease Session，用于后续服务注册；最后将 Registry 实例注册到 gRPC Resolver 中，使得所有后续的 RPC 调用都能通过注册中心发现服务。这种集中式的初始化管理避免了分散在各处的配置代码，便于统一调优和故障排查。

Sources: [etcd.go](internal/ioc/etcd.go#L1-L10), [grpc.go](internal/ioc/grpc.go#L25-L30)

## 服务治理的下一站：故障转移与容错

注册发现与负载均衡构建了服务调用的基础能力，当服务实例发生故障时，如何快速感知并自动切换到健康实例，则需要引入更完善的容错机制。下一章节将深入探讨故障转移策略，包括熔断降级、重试机制、超时控制等模式，构建高可用架构的完整防线。

推荐阅读：[故障转移：容错机制与降级方案](17-gu-zhang-zhuan-yi-rong-cuo-ji-zhi-yu-jiang-ji-fang-an)