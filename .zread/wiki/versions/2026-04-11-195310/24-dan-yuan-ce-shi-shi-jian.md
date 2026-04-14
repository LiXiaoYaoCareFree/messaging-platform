通知平台项目采用了**分层测试策略**，构建了完整的单元测试与集成测试体系，通过Wire依赖注入框架实现测试环境的快速搭建与组件隔离，确保核心业务逻辑的正确性与系统稳定性。项目目前共有 44 个测试文件，覆盖了从领域服务到基础设施的各个层次。

## 测试架构设计

项目采用 `internal/test` 作为测试基础设施的统一入口，将测试工具类、集成测试和测试依赖注入分离管理。测试架构遵循"金字塔模型"原则，大量集成测试位于 `internal/test/integration` 目录，通过真实组件组合验证业务流程的正确性。

**测试工具封装**提供了标准化的 HTTP 响应记录器和统一的结果模型。`httptest.go` 封装了 `ekit` 库的 JSON 响应记录器，支持泛型的类型安全断言；`Result[T]` 结构体定义了统一的 API 响应格式（Code、Msg、Data 三字段），使测试断言代码一致且可读。

Sources: [httptest.go](internal/test/httptest.go#L1-L8)
Sources: [result.go](internal/test/result.go#L1-L8)

## 测试依赖注入体系

测试环境通过独立的 Wire 依赖注入体系实现组件组装，位于 `internal/test/ioc` 目录。每个业务模块都有独立的 Wire 配置文件（如 `callback/wire.go`、`notification/wire.go`），生成 `wire_gen.go` 文件完成依赖注入代码生成。这种设计使得测试环境与生产环境配置解耦，同时保持了依赖注入的一致性。

`App` 结构体作为测试应用的核心容器，聚合了所有主要服务和仓库组件：包括 GrpcServer、定时任务队列（Tasks、Crons）、各类业务服务（CallbackSvc、NotificationSvc、ProviderSvc 等）及其对应的仓库接口。`StartTasks` 方法支持异步启动后台任务，确保测试环境完整模拟生产行为。

Sources: [app.go](internal/test/ioc/app.go#L1-L53)

## 集成测试实践

集成测试位于 `internal/test/integration` 目录，覆盖通知发送、供应商管理、模板处理、配额控制、分片调度等核心业务场景。测试命名遵循 `{功能模块}_test.go` 格式，清晰的文件组织使得测试定位与维护更加高效。测试类型包括：

- **业务流程测试**：`notification_test.go`、`callback_service_test.go`、`provider_test.go`
- **基础设施测试**：`connpool_test.go`、`idempotent_test.go`、`ratelimit_event_test.go`
- **分片调度测试**：`sharding_notification_test.go`、`sharding_txnotification_task_test.go`
- **容错机制测试**：`timeout_test.go`、`isolation_test.go`

测试数据隔离通过 `testdata` 目录管理（如 `testdata/isolation/core.go`），确保测试数据的独立性与可重复性。

Sources: [integration/](internal/test/integration/)

## 测试辅助组件

测试依赖注入配置文件（`db.go`、`redis.go`、`etcd.go`、`mq.go`）提供了数据库、缓存、服务注册中心、消息队列的基础设施初始化逻辑。`provider.go` 负责组装测试供应商组件，`dlock.go` 配置分布式锁，`id.go` 提供ID生成器。这套完整的 IOC 配置体系使得测试环境能够快速启动并具备生产环境的核心能力。

测试 HTTP/gRPC 服务器通过 `testgrpc/server.go` 搭建轻量级测试服务端，配合真实的数据库连接池、缓存实例进行端到端验证，避免了 Mock 过度使用导致的测试失真问题。

Sources: [ioc/](internal/test/ioc/)

## 下一步学习

完成单元测试实践的学习后，建议继续阅读 [集成测试体系](25-ji-cheng-ce-shi-ti-xi) 了解完整的集成测试设计方案与最佳实践。