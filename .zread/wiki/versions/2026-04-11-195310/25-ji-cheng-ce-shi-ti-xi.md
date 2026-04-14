集成测试体系是保障通知平台各组件协同工作正确性的关键防线，通过分层隔离的测试策略确保领域服务、基础设施与消息队列等组件在接近生产环境场景下的行为符合预期。该体系采用依赖注入容器构建测试环境，基于 testify/suite 框架实现测试生命周期管理，并利用 Wire 工具自动生成依赖装配代码，实现了高可维护性、高可靠性的端到端验证机制。

## 测试架构设计

集成测试采用三层架构设计，从测试基础设施、测试依赖容器到业务测试用例逐层构建，每层职责清晰且可复用。测试框架通过 `internal/test` 目录提供公共基础设施，`integration` 子目录实现业务集成测试，`ioc` 子目录管理各测试场景的依赖注入配置。这种分层设计使测试代码既有良好的组织结构，又具备高度的复用能力。

**集成测试架构分层图**：

```mermaid
graph TB
    subgraph "测试基础设施层"
        A[HTTP测试工具<br/>httptest.go] --> B[测试结果封装<br/>result.go]
        C[测试依赖配置<br/>test/ioc/*.go]
    end
    
    subgraph "测试容器层"
        D[Wire依赖注入<br/>integration/ioc/*/wire.go]
        E[测试应用结构<br/>App struct]
        D --> E
    end
    
    subgraph "集成测试层"
        F[通知服务测试]
        G[供应商管理测试]
        H[模板处理器测试]
        I[分片调度测试]
        J[限流与熔断测试]
        K[幂等性测试]
        L[超时控制测试]
        E --> F
        E --> G
        E --> H
        E --> I
        E --> J
        E --> K
        E --> L
    end
    
    subgraph "测试数据管理"
        M[数据库初始化<br/>InitDBAndTables]
        N[测试数据清理<br/>TearDownTest]
        M --> F
        N --> F
    end
```

Sources: [httptest.go](internal/test/httptest.go#L1-L8), [result.go](internal/test/result.go#L1-L8), [app.go](internal/test/ioc/app.go#L1-L53)

## 测试生命周期管理

集成测试采用 testify/suite 框架实现测试生命周期管理，通过 `SetupSuite` 在测试套件启动前初始化数据库连接和依赖容器，通过 `TearDownTest` 在每个测试用例执行后清理数据状态，确保测试间的完全隔离。这种设计既避免了全局状态污染，又通过复用数据库连接提高了测试执行效率。

**测试套件标准结构**：

```go
type NotificationServiceTestSuite struct {
    suite.Suite
    db              *egorm.Component          // 数据库连接
    svc             notificationsvc.Service  // 服务实例
    repo            repository.NotificationRepository
    quotaRepo       repository.QuotaRepository
    callbackLogRepo repository.CallbackLogRepository
    quotaCache      cache.QuotaCache
}

func (s *NotificationServiceTestSuite) SetupSuite() {
    s.db = testioc.InitDBAndTables()           // 初始化数据库和表结构
    svc := notificationioc.Init()              // 注入依赖容器
    s.svc, s.repo, s.quotaRepo = svc.Svc, svc.Repo, svc.QuotaRepo
}

func (s *NotificationServiceTestSuite) TearDownTest() {
    s.db.Exec("TRUNCATE TABLE `notifications`")  // 清空测试数据
    s.db.Exec("TRUNCATE TABLE `quotas`")
    s.db.Exec("TRUNCATE TABLE `callback_logs`")
}
```

测试套件通过字段的组合方式持有所有必需的依赖，包括数据库连接、服务实例、仓储层和缓存组件，这种设计使得测试用例可以直接访问各个层次的组件，便于验证跨层交互的正确性。`SetupSuite` 的初始化过程采用两步策略：先通过 `InitDBAndTables` 建立数据库连接并迁移表结构，再通过 Wire 生成的 `Init` 函数装配完整的依赖容器。

Sources: [notification_test.go](internal/test/integration/notification_test.go#L1-L200)

## 依赖注入容器设计

测试环境下的依赖注入容器遵循生产环境的设计模式，但针对测试场景做了特殊优化。每个测试域（如通知服务、供应商管理、模板配置）都有独立的 Wire 配置文件，通过生成对应的 `wire_gen.go` 文件实现编译期依赖检查。容器初始化时自动装配服务层、仓储层、缓存层和外部依赖，形成完整的测试环境。

**Wire依赖注入配置示例**：

```mermaid
graph LR
    subgraph "Wire配置文件"
        A[wire.go<br/>依赖声明]
        B[wire_gen.go<br/>生成代码]
    end
    
    subgraph "容器初始化流程"
        C[数据库组件] --> D[仓储层实例]
        E[Redis组件] --> F[缓存层实例]
        G[Etcd组件] --> H[注册中心客户端]
        I[Kafka组件] --> J[消息生产者/消费者]
        D --> K[服务层实例]
        F --> K
        H --> K
        J --> K
    end
    
    A --> B
    B --> C
    B --> E
    B --> G
    B --> I
```

**集成测试容器结构**：

```go
type App struct {
    GrpcServer *egrpc.Component          // gRPC服务器
    Tasks      []prodioc.Task           // 异步任务列表
    Crons      []ecron.Ecron            // 定时任务列表
    
    // 核心服务层
    NotificationSvc     notificationsvc.Service
    SendNotificationSvc notificationsvc.SendService
    CallbackSvc         callback.Service
    ProviderSvc         providersvc.Service
    QuotaSvc            quotasvc.Service
    TemplateSvc         templatesvc.ChannelTemplateService
    ConfigSvc           configsvc.BusinessConfigService
    TxNotificationSvc   notificationsvc.TxNotificationService
    
    // 仓储层
    NotificationRepo    repository.NotificationRepository
    CallbackLogRepo     repository.CallbackLogRepository
    ProviderRepo        repository.ProviderRepository
    QuotaRepo           repository.QuotaRepository
    TemplateRepo        repository.ChannelTemplateRepository
    ConfigRepo          repository.BusinessConfigRepository
    TxNotificationRepo  repository.TxNotificationRepository
}
```

App 结构体通过组合方式将服务器、任务队列、服务层和仓储层纳入统一管理，测试用例可通过访问不同的字段验证跨层交互。这种设计使测试环境与生产环境保持架构一致性，降低了测试代码的理解成本。各测试域的 Wire 配置文件位于 `integration/ioc/` 子目录，按业务领域组织，如 `notification/wire.go`、`provider/wire.go`、`template/wire.go` 等。

Sources: [app.go](internal/test/ioc/app.go#L1-L53)

## 测试覆盖范围

集成测试体系覆盖通知平台的核心业务流程和高可用特性，通过场景化测试用例验证复杂业务逻辑的正确性。测试范围横跨通知发送全流程、供应商管理、模板配置、配额控制、分片调度、限流熔断、幂等性保证等多个关键领域，形成完整的质量防护网。

**测试范围矩阵**：

| 测试文件 | 测试目标 | 核心验证点 |
|---------|---------|-----------|
| `notification_test.go` | 通知服务 | 创建、批量创建、状态流转、唯一索引冲突 |
| `provider_test.go` | 供应商管理 | 供应商注册、健康检查、故障切换 |
| `template_handler_test.go` | 模板处理器 | 模板渲染、参数校验、多语言支持 |
| `config_test.go` | 业务配置 | 配置读取、缓存更新、热加载 |
| `callback_service_test.go` | 回调服务 | 状态回调、重试机制、日志记录 |
| `tx_notification_test.go` | 事务通知 | 事务消息、最终一致性、补偿机制 |
| `sharding_notification_test.go` | 分片调度 | 分片策略、路由算法、负载均衡 |
| `ratelimit_event_test.go` | 限流控制 | 令牌桶算法、滑动窗口、降级触发 |
| `idempotent_test.go` | 幂等性保证 | 去重检测、并发控制、过期清理 |
| `timeout_test.go` | 超时控制 | 超时检测、任务取消、资源清理 |
| `isolation_test.go` | 隔离机制 | 资源隔离、故障隔离、降级隔离 |
| `registry_test.go` | 服务注册 | 服务发现、健康检查、负载均衡 |
| `connpool_test.go` | 连接池 | 连接管理、池化策略、泄漏检测 |

每个测试文件采用表驱动测试模式组织测试用例，通过定义结构化的测试数据切片，覆盖正常路径、边界条件和异常场景。测试用例包含 `name` 标识、`before` 准备函数、`after` 验证函数和 `assertErrFunc` 断言函数，形成清晰的测试结构。

**表驱动测试结构**：

```go
tests := []struct {
    name          string
    before        func(t *testing.T, notification domain.Notification)
    after         func(t *testing.T, expected, actual domain.Notification)
    notification  domain.Notification
    assertErrFunc assert.ErrorAssertionFunc
}{
    {
        name: "创建成功",
        before: func(t *testing.T, notification domain.Notification) {
            _ = s.createTestQuota(t, notification)  // 准备配额数据
        },
        notification: createTestNotification(),
        assertErrFunc: assert.NoError,
        after: func(t *testing.T, expected, actual domain.Notification) {
            assert.NotZero(t, actual.ID)
            assert.Equal(t, expected.BizID, actual.BizID)
        },
    },
}
```

测试用例通过 `before` 函数准备前置条件（如创建配额、设置缓存），通过 `after` 函数验证后置条件（如数据持久化、状态变更），通过 `assertErrFunc` 灵活断言错误类型，这种模式使测试代码具有高度的可读性和可维护性。

Sources: [notification_test.go](internal/test/integration/notification_test.go#L93-L178)

## 测试数据管理策略

集成测试的数据管理采用"初始化-隔离-清理"三阶段策略，确保测试数据的独立性和可重复性。数据库初始化阶段通过 `InitDBAndTables` 函数创建数据库连接并迁移表结构，数据隔离阶段通过事务或数据库级隔离保证测试间互不干扰，数据清理阶段通过 `TearDownTest` 清空表数据维持环境洁净度。

**测试数据生命周期**：

```mermaid
sequenceDiagram
    participant T as 测试套件
    participant DB as 测试数据库
    participant Cache as Redis缓存
    
    Note over T: SetupSuite阶段
    T->>DB: InitDBAndTables()
    DB-->>T: 返回数据库连接
    T->>Cache: 初始化Redis连接
    
    loop 每个测试用例
        Note over T: 测试准备阶段
        T->>DB: 创建测试数据(配额/通知/模板)
        T->>Cache: 设置缓存状态
        
        Note over T: 测试执行阶段
        T->>DB: 执行业务操作
        DB-->>T: 返回结果
        T->>Cache: 验证缓存状态
        
        Note over T: TearDownTest阶段
        T->>DB: TRUNCATE TABLE notifications
        T->>DB: TRUNCATE TABLE quotas
        T->>Cache: 清空测试缓存
    end
```

**数据清理策略对比**：

| 清理方式 | 实现手段 | 性能影响 | 数据一致性 | 适用场景 |
|---------|---------|---------|-----------|---------|
| TRUNCATE | `TRUNCATE TABLE` | 低 | 重置自增ID | 大部分测试场景 |
| DELETE | `DELETE FROM` | 中 | 保留自增ID | 需保留部分数据的场景 |
| 事务回滚 | `ROLLBACK` | 高 | 完全回滚 | 并发测试、性能测试 |
| 数据库快照 | Docker容器重建 | 高 | 完全重置 | CI/CD流水线 |

当前集成测试主要采用 TRUNCATE 方式清理数据，这种方式执行速度快、资源消耗低，适合大部分业务逻辑验证场景。`TearDownTest` 方法执行多个 TRUNCATE 语句清除所有相关表的数据，确保下一个测试用例在干净的环境中执行。对于需要验证数据库状态变更的测试，通过 `assertNotification` 等辅助函数验证关键字段，而非逐一比对所有字段。

Sources: [notification_test.go](internal/test/integration/notification_test.go#L36-L45)

## 高级测试模式

集成测试体系实现了多种高级测试模式，以应对分布式系统特有的复杂场景。分片调度测试验证数据分片和任务分配的正确性，超时控制测试验证任务取消和资源清理机制，隔离测试验证资源隔离和故障隔离策略，这些测试模式确保系统在高并发、故障场景下的行为符合预期。

**分片调度测试验证点**：

`sharding_notification_test.go` 和相关文件验证分片调度核心逻辑，包括分片键计算、路由算法、负载均衡策略。测试覆盖单分片场景、多分片场景、分片重平衡场景，确保通知数据根据业务规则均匀分布到不同的数据库实例或任务队列。

**超时控制测试设计**：

`timeout_test.go` 验证超时检测机制的正确性，测试用例模拟长时间运行的任务，验证超时后任务的取消、资源的释放、状态的回滚等关键行为。测试通过 `context.WithTimeout` 设置超时上下文，通过 select 监听超时信号，确保超时后能及时回收资源。

**隔离机制测试策略**：

`isolation_test.go` 验证资源隔离和故障隔离机制，测试数据存放在 `testdata/isolation/core.go`，通过模拟不同隔离级别的故障场景，验证系统的降级行为和恢复能力。隔离测试关注的核心指标包括：故障检测时间、降级触发条件、资源回收完整性、服务恢复时间。

**高级测试模式对比**：

| 测试模式 | 验证目标 | 实现难点 | 技术手段 |
|---------|---------|---------|---------|
| 分片调度测试 | 数据分布均匀性 | 分片键冲突、重平衡 | 分片算法验证、统计分布均匀度 |
| 超时控制测试 | 资源及时回收 | 协程泄漏、死锁 | context超时、select监听、资源追踪 |
| 隔离机制测试 | 故障隔离有效性 | 依赖模拟、状态验证 | 故障注入、降级验证、资源监控 |
| 并发测试 | 线程安全性 | 竞态条件、死锁 | goroutine并发、sync.WaitGroup |
| 幂等性测试 | 重复请求处理 | 分布式锁、过期清理 | Redis SETNX、唯一索引 |

Sources: [notification_test.go](internal/test/integration/notification_test.go#L1-L1044)

## 测试工具与辅助函数

集成测试体系提供丰富的测试工具和辅助函数，简化测试代码编写并提高测试可读性。HTTP测试工具通过泛型封装简化响应解析，测试辅助函数封装常见的数据准备和验证操作，Mock组件模拟外部依赖行为，这些工具函数共同构成了高效的测试开发体验。

**测试辅助函数示例**：

```go
// 创建测试通知对象的工厂函数
func (s *NotificationServiceTestSuite) createTestNotification(bizID int64) domain.Notification {
    now := time.Now()
    return domain.Notification{
        BizID:     bizID,
        Key:       fmt.Sprintf("test-key-%d-%d", now.Unix(), rand.Int()),
        Receivers: []string{"13800138000"},
        Channel:   domain.ChannelSMS,
        Template: domain.Template{
            ID:        100,
            VersionID: 1,
            Params:    map[string]string{"code": "123456"},
        },
        ScheduledSTime: now,
        ScheduledETime: now.Add(1 * time.Hour),
        Status:         domain.SendStatusPending,
    }
}

// 验证通知对象字段的辅助函数
func (s *NotificationServiceTestSuite) assertNotification(t *testing.T, 
    expected domain.Notification, actual domain.Notification) {
    assert.NotZero(t, actual.ID)
    assert.Equal(t, expected.BizID, actual.BizID)
    assert.Equal(t, expected.Key, actual.Key)
    assert.Equal(t, expected.Receivers, actual.Receivers)
    assert.Equal(t, expected.Channel, actual.Channel)
    assert.Equal(t, expected.Template, actual.Template)
}
```

**测试结果封装工具**：

`result.go` 定义的 `Result[T]` 结构体统一封装HTTP响应格式，包含 `Code` 错误码、`Msg` 错误消息和 `Data` 泛型数据字段。`httptest.go` 提供的 `NewJSONResponseRecorder` 函数创建类型安全的响应记录器，自动将HTTP响应反序列化为 `Result[T]` 类型，简化响应数据的提取和验证。

这些辅助函数和测试工具封装了重复性的测试逻辑，使测试用例聚焦于业务验证本身。工厂函数负责构造测试数据，验证函数负责断言期望状态，工具函数负责简化响应解析，这种分工使测试代码具有声明式的风格，提高了测试的可读性和可维护性。

Sources: [result.go](internal/test/result.go#L1-L8), [httptest.go](internal/test/httptest.go#L1-L8), [notification_test.go](internal/test/integration/notification_test.go#L48-L68)

## 测试执行与构建标签

集成测试通过构建标签实现与单元测试的隔离执行，测试文件顶部添加 `//go:build e2e` 标签确保只有显式指定标签时才执行集成测试。这种设计使开发者能在本地快速运行单元测试，而将耗时较长的集成测试留给CI/CD流水线或特定测试阶段。

**构建标签使用规范**：

```go
//go:build e2e

package integration

import (
    "testing"
    // ...
)

func TestNotificationServiceSuite(t *testing.T) {
    suite.Run(t, new(NotificationServiceTestSuite))
}
```

**测试执行命令分类**：

| 执行命令 | 标签参数 | 执行范围 | 执行时机 |
|---------|---------|---------|---------|
| `go test ./...` | 无 | 仅单元测试 | 本地开发阶段 |
| `go test -tags=e2e ./internal/test/integration/...` | e2e | 集成测试 | CI/CD流水线 |
| `go test -tags=e2e -run TestNotification ./...` | e2e | 特定集成测试 | 调试阶段 |
| `go test -cover ./...` | 无 | 单元测试覆盖率统计 | 代码质量检查 |
| `make e2e` | e2e | 全部集成测试 | 发布前验证 |

构建标签机制避免了集成测试的频繁执行影响开发效率，同时保证了集成测试在代码合并、版本发布等关键节点的执行。CI/CD流水线通过配置 `-tags=e2e` 参数触发集成测试，结合数据库容器、Redis容器等依赖服务，构建完整的端到端测试环境。

Sources: [notification_test.go](internal/test/integration/notification_test.go#L1-L2)

## 测试环境配置

集成测试环境的配置通过 `internal/test/ioc` 目录下的配置文件管理，包括数据库连接、Redis连接、Etcd连接、Kafka连接等基础组件的初始化。每个组件提供独立的初始化函数，通过依赖注入的方式组装到测试容器中，测试用例直接访问容器中的组件实例。

**测试环境组件架构**：

```mermaid
graph TB
    subgraph "测试环境配置层"
        A[db.go<br/>数据库初始化]
        B[redis.go<br/>Redis初始化]
        C[etcd.go<br/>Etcd初始化]
        D[mq.go<br/>消息队列初始化]
        E[id.go<br/>ID生成器初始化]
        F[dlock.go<br/>分布式锁初始化]
        G[provider.go<br/>服务提供者初始化]
    end
    
    subgraph "测试容器组装层"
        H[set.go<br/>依赖集合定义]
    end
    
    subgraph "集成测试场景"
        I[通知服务测试]
        J[供应商管理测试]
        K[模板配置测试]
    end
    
    A --> H
    B --> H
    C --> H
    D --> H
    E --> H
    F --> H
    G --> H
    
    H --> I
    H --> J
    H --> K
```

测试环境配置与生产环境配置保持结构一致性，但使用独立的配置参数。数据库连接使用测试专用的数据库实例或Docker容器，Redis连接使用独立的命名空间避免键冲突，Etcd连接使用独立的租约和目录。这种隔离策略确保测试执行不会影响生产环境，同时使测试环境尽可能接近生产配置。

Sources: [notification_test.go](internal/test/integration/notification_test.go#L28-L35)

## 与测试体系的关联

集成测试体系与单元测试体系共同构成通知平台的质量保障网络，单元测试验证单个组件的内部逻辑，集成测试验证组件间的交互正确性。两个测试层次相互补充，单元测试关注代码覆盖率和方法行为，集成测试关注业务流程和跨层集成，通过组合执行实现全方位的质量验证。

**测试层次职责划分**：

| 测试层次 | 验证焦点 | 执行速度 | 实现位置 | Mock策略 |
|---------|---------|---------|---------|---------|
| 单元测试 | 单个方法/函数 | 毫秒级 | `*_test.go` 同目录 | Mock外部依赖 |
| 集成测试 | 组件交互/业务流程 | 秒级 | `internal/test/integration` | 真实依赖 |
| 端到端测试 | 完整业务场景 | 分钟级 | 外部测试系统 | 生产环境 |

建议在阅读本文档后，继续学习 [单元测试实践](24-dan-yuan-ce-shi-shi-jian) 了解单元测试的设计原则，或阅读 [容灾切换机制](14-rong-zai-qie-huan-ji-zhi) 了解集成测试验证的核心高可用特性。通过理解测试体系与业务特性的结合，能更深刻地把握通知平台的质量保障全貌。