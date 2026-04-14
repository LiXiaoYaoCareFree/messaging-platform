通知平台采用 Protocol Buffers 作为接口定义语言，通过现代化的 Buf 工具链实现 API 优先的设计方法论。本页面深入解析 proto 文件的组织架构、代码生成机制以及核心 API 设计模式，帮助中级开发者理解如何构建可维护、可扩展的 gRPC 服务接口。

## 接口定义架构

项目采用分层组织的 proto 文件结构，按照业务领域和服务边界进行模块化划分。`api/proto` 目录作为接口定义的单一真实来源，包含四个核心子模块：notification 目录定义通知发送的核心服务接口，client 目录定义业务方需要实现的回调接口，config 目录管理配置相关的 API 定义，helloworld 目录提供快速入门示例。

Sources: [api/proto directory structure](api/proto#L1-L22)

每个子模块遵循版本化目录布局（v1/），这种设计为未来的 API 演进提供了向后兼容的基础。生成的 Go 代码统一输出到 `api/proto/gen` 目录，保持源定义与生成代码的清晰分离。Buf 配置文件 `buf.yaml` 声明了对 Google APIs 的依赖，使用了 FILE 级别的兼容性检查，并采用标准的 lint 规则集合。

Sources: [buf.yaml](api/proto/buf.yaml#L1-L23)

```mermaid
graph TB
    A[Proto源文件<br/>api/proto] --> B[Buf Build工具链]
    B --> C1[protoc-gen-go<br/>消息结构体]
    B --> C2[protoc-gen-validate<br/>验证逻辑]
    B --> C3[protoc-gen-go-grpc<br/>服务桩代码]
    
    C1 --> D[生成代码<br/>api/proto/gen]
    C2 --> D
    C3 --> D
    
    A1[notification/v1] --> A
    A2[client/v1] --> A
    A3[config/v1] --> A
    A4[helloworld/v1] --> A
    
    D --> E[internal/service<br/>业务实现]
    
    style A fill:#e1f5ff
    style B fill:#fff4e1
    style D fill:#e8f5e9
    style E fill:#f3e5f5
```

## 代码生成配置

Buf 的代码生成通过 `buf.gen.yaml` 配置文件驱动，采用声明式配置管理三个核心插件。配置启用了 managed mode，统一覆盖 Go 包名前缀为 `gitee.com/flycash/notification-platform/api/proto/gen`，确保所有生成代码具有一致的导入路径。

Sources: [buf.gen.yaml](buf.gen.yaml#L1-L27)

三个插件的职责分工明确：protoc-gen-go 负责生成 Protocol Buffers 消息的 Go 结构体和序列化代码，使用 `paths=source_relative` 选项保持目录结构与源文件一致；protoc-gen-validate-go 生成字段验证逻辑方法，支持复杂的业务规则校验；protoc-gen-go-grpc 生成 gRPC 服务的客户端和服务端桩代码，特别设置了 `require_unimplemented_servers=false` 以支持渐进式服务实现。

| 插件名称 | 输出目录 | 核心功能 | 关键参数 |
|---------|---------|---------|---------|
| buf.build/protocolbuffers/go | api/proto/gen | 生成消息结构体、序列化/反序列化代码 | paths=source_relative |
| buf.build/bufbuild/validate-go | api/proto/gen | 生成字段验证方法，支持 required/range/string 等规则 | paths=source_relative |
| buf.build/grpc/go | api/proto/gen | 生成 gRPC 服务接口定义、客户端/服务端桩代码 | paths=source_relative, require_unimplemented_servers=false |

生成的文件命名遵循规范：消息定义生成 `.pb.go` 文件，验证逻辑生成 `.pb.validate.go` 文件，gRPC 服务生成 `_grpc.pb.go` 文件。这种分离设计使得开发者可以轻松区分框架生成代码与手写扩展代码。

Sources: [generated files listing](api/proto/gen/notification/v1#L1-L10)

## 核心数据模型设计

通知服务的 proto 定义采用丰富的枚举类型表达业务状态机。Channel 枚举定义了三种核心渠道类型（SMS/EMAIL/IN_APP），SendStatus 枚举描述了通知的完整生命周期状态（从 PREPARE 到 SUCCEEDED/FAILED），ErrorCode 枚举提供了细粒度的错误分类，涵盖参数校验、模板查找、配额控制等十二种错误场景。

Sources: [notification.proto enums](api/proto/notification/v1/notification.proto#L17-L65)

**SendStrategy** 设计采用 oneof 实现策略模式，支持五种发送策略：立即发送、延迟发送、定时发送、时间窗口内发送、截止期限前发送。这种设计利用 Protocol Buffers 的 oneof 特性，保证同一时刻只有一种策略生效，避免了类型混乱，同时为未来的策略扩展预留了空间。

Sources: [notification.proto SendStrategy](api/proto/notification/v1/notification.proto#L67-L99)

**Notification** 消息作为核心领域对象，包含业务标识 key、接收者列表、渠道类型、模板 ID 和参数映射、发送策略等关键信息。字段编号设计体现了演进思维：已占用的字段编号（如 template_version）被注释保留，新字段只能追加在末尾，这种做法确保了前后端协议的向后兼容性。

Sources: [notification.proto Notification](api/proto/notification/v1/notification.proto#L119-L140)

## 服务接口设计模式

NotificationService 定义了八组 RPC 方法，遵循同步/异步双轨设计和事务性操作模式。同步发送方法立即返回发送结果，适合需要实时反馈的场景；异步发送方法仅返回通知 ID 和错误信息，实际发送结果通过回调机制推送给调用方，适合高吞吐量的批量处理场景。

Sources: [notification.proto service](api/proto/notification/v1/notification.proto#L101-L117)

事务性发送采用经典的两阶段提交模式：TxPrepare 准备事务消息进入 PREPARE 状态，TxCommit 确认发送使消息进入 PENDING 状态等待调度，TxCancel 取消发送将消息标记为 CANCELED 状态。这种设计支持业务方在本地事务中协调通知发送，保证业务操作与通知发送的最终一致性。

Sources: [notification.proto TxPrepare](api/proto/notification/v1/notification.proto#L107-L116)

CallbackService 定义了反向调用接口，要求业务方实现 HandleNotificationResult 方法接收异步发送的结果通知。请求消息携带通知 ID、原始请求和发送结果三个关键信息，响应消息返回处理成功标志。这种设计建立了通知平台与业务系统之间的双向通信契约。

Sources: [client/v1/notification.proto](api/proto/client/v1/notification.proto#L1-L30)

```mermaid
sequenceDiagram
    participant B as 业务系统
    participant P as 通知平台
    participant S as 发送渠道
    
    Note over B,P: 同步发送流程
    B->>P: SendNotification
    P->>S: 实际发送
    S-->>P: 发送结果
    P-->>B: 返回完整结果
    
    Note over B,P: 异步发送流程
    B->>P: SendNotificationAsync
    P-->>B: 返回通知ID(PENDING)
    P->>S: 异步发送
    S-->>P: 发送结果
    P->>B: HandleNotificationResult
    B-->>P: 处理确认
    
    Note over B,P: 事务发送流程
    B->>P: TxPrepare
    P-->>B: 返回通知ID(PREPARE)
    B->>B: 执行本地事务
    alt 事务成功
        B->>P: TxCommit
        P->>S: 发送通知
    else 事务失败
        B->>P: TxCancel
    end
```

## API 设计最佳实践

Proto 文件的 lint 配置展示了设计约束与实用性的平衡。标准规则集合确保命名一致性和风格统一，但显式排除了 ENUM_VALUE_PREFIX 和 ENUM_ZERO_VALUE_SUFFIX 规则，允许使用更自然的命名风格（如 SMS 而非 CHANNEL_SMS），零值统一使用 _UNSPECIFIED 后缀保证清晰的语义。

Sources: [buf.yaml lint rules](api/proto/buf.yaml#L10-L20)

依赖管理声明了对 `buf.build/googleapis/googleapis` 的依赖，使得 proto 文件可以引用 Google 标准类型（如 google.protobuf.Timestamp）。Breaking change 检查使用 FILE 级别策略，在保证向后兼容性的同时提供适度的演进灵活性。

Sources: [buf.yaml dependencies](api/proto/buf.yaml#L3-L7)

字段演进策略体现在注释中保留的字段定义：template_version 字段虽然当前未使用，但保留了字段编号 5，防止未来重新引入时使用新的编号破坏兼容性。这种实践提醒开发者：字段编号是不可再生的资源，撤销的字段应该保留注释而非删除，避免编号重用导致的协议混乱。

Sources: [notification.proto field comments](api/proto/notification/v1/notification.proto#L133-L137)

## 开发工作流建议

使用 Buf 工具链的开发流程保持简洁：修改 proto 文件后执行 `buf generate` 命令触发代码生成，所有插件自动执行并输出到统一目录。生成的代码无需手动管理，直接通过 Go 模块导入即可使用。建议在 CI/CD 流水线中集成 `buf breaking` 命令检测破坏性变更，`buf lint` 命令验证 API 设计规范。

下一步建议阅读 [领域驱动设计架构](5-ling-yu-qu-dong-she-ji-jia-gou) 理解整体架构思想，或直接跳转 [通知发送领域](7-tong-zhi-fa-song-ling-yu) 深入了解 Notification 服务的业务实现细节。若关注服务间通信机制，[Kafka消息处理](18-kafkaxiao-xi-chu-li) 展示了异步消息的生产与消费模式。