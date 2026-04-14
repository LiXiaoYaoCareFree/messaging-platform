通知平台采用 gRPC 作为核心服务间通信协议，通过 Buf 工具链实现 Protocol Buffers 的规范化管理和自动化代码生成，确保接口定义的一致性、可维护性和跨语言兼容性。整个体系构建在 Proto3 语法基础上，集成了参数验证、服务定义和类型管理，为分布式架构提供强类型的接口契约。

## 协议定义体系

项目在 `api/proto` 目录下组织所有 Protocol Buffers 定义文件，采用**按业务域分包**的组织策略，将不同业务模块的接口定义隔离开来。当前定义了四个核心业务域：`client` 提供给外部业务方调用的通知发送接口，`notification` 平台内部的通知管理与查询接口，`config` 配置管理接口，以及 `helloworld` 用于演示和测试的基础示例接口。每个业务域都采用版本化目录结构（如 `v1`），为接口演进提供向前兼容的能力。_BUF 工具配置文件 `buf.yaml` 声明了项目依赖 Google APIs 作为基础类型库，并启用 `STANDARD` lint 规则集来强制代码质量，排除 ENUM_VALUE_PREFIX 等与项目风格不匹配的规则。_

Sources: [buf.yaml](api/proto/buf.yaml#L1-L23)

## 代码生成配置

Buf 通过 `buf.gen.yaml` 配置文件声明代码生成流水线，该配置采用声明式风格，将 protoc 传统命令行参数转化为结构化配置。配置文件定义了三个关键插件：`buf.build/protocolbuffers/go` 生成 Go 语言的 Protobuf 消息类型定义，`buf.build/bufbuild/validate-go` 基于字段注解生成参数验证逻辑，`buf.build/grpc/go` 生成 gRPC 服务端和客户端骨架代码。所有插件都指定 `paths=source_relative` 选项，保证生成的代码目录结构与 proto 文件路径一一对应，避免包路径混乱。`managed.override` 配置通过 `go_package_prefix` 统一所有生成代码的 Go 包名前缀为 `gitee.com/flycash/notification-platform/api/proto/gen`，确保生成的代码可以被正确导入。`require_unimplemented_servers=false` 选项禁用了 gRPC 对未实现方法的强制约束，为服务的渐进式演进提供灵活性。_

Sources: [buf.gen.yaml](buf.gen.yaml#L1-L27)

## 代码生成流程

```mermaid
flowchart LR
    A[Proto 文件] --> B[Buf Lint 检查]
    B --> C[Buf Breaking 检查]
    C --> D[protoc-gen-go]
    D --> E[生成消息类型 .pb.go]
    C --> F[protoc-gen-validate-go]
    F --> G[生成验证逻辑 .pb.validate.go]
    C --> H[protoc-gen-go-grpc]
    H --> I[生成 gRPC 骨架 _grpc.pb.go]
    E --> J[统一输出 gen/ 目录]
    G --> J
    I --> J
```

代码生成流程从 Proto 源文件出发，首先执行 Buf Lint 进行静态分析，检查命名规范、字段编号、包结构等是否符合最佳实践，随后执行 Breaking Change 检测，防止破坏性变更被引入已发布的接口。通过验证后，Buf 调用三个代码生成插件并行工作，protoc-gen-go 插件将每个 message 定义转化为 Go 结构体，包含序列化/反序列化方法、字段访问器和反射支持，protoc-gen-validate-go 插件根据字段上的 `validate` 注解（如 `string min_len = 1`）生成校验方法，protoc-gen-go-grpc 插件为每个 service 生成客户端接口和服务端注册函数。所有生成的代码统一输出到 `api/proto/gen` 目录，按照 Proto 文件的目录结构镜像组织，开发者通过 `buf generate` 命令触发整个生成过程。_

Sources: [buf.gen.yaml](buf.gen.yaml#L10-L27)

## 业务接口定义示例

通知平台定义了四类核心 Proto 服务接口，每类服务对应一个独立的业务领域和 Proto 文件。`client/v1/notification.proto` 定义面向业务方的通知发送接口，包含同步发送、批量发送和事务通知等核心方法，所有请求消息都集成了 validate 规则，在代码生成后自动获得参数校验能力。`notification/v1/notification.proto` 和 `notification_query.proto` 定义平台内部的管理接口，涵盖通知状态查询、重试触发、批量导出等运维操作。`config/v1/config.proto` 提供配置热更新接口，支持动态调整渠道权重、限流参数和降级策略。`helloworld/v1/helloworld.proto` 作为最小示例展示标准的 gRPC Greeter 服务，包含 SayHello 方法及其请求/响应消息定义，为新手开发者提供学习范本。所有 Proto 文件都采用版本化包名（如 `client.v1`），包名与目录结构保持一致，确保生成代码的可追溯性和可维护性。_

Sources: [client/v1/notification.proto](api/proto/client/v1/notification.proto)  
Sources: [notification/v1/notification.proto](api/proto/notification/v1/notification.proto)  
Sources: [config/v1/config.proto](api/proto/config/v1/config.proto)  
Sources: [helloworld/v1/helloworld.proto](api/proto/helloworld/v1/helloworld.proto)

## 参数验证机制

项目通过 protoc-gen-validate 插件实现声明式的参数验证，开发者在 Proto 字段上添加验证注解，生成代码时自动获得校验逻辑。常见的验证规则包括字符串的 `min_len`、`max_len`、`pattern`，整数的 `gt`、`lt`、`in`，嵌套消息的 `required`，以及数组字段的 `min_items`、`max_items` 和 `unique`。生成的 `Validate() error` 方法可在服务端入口处统一调用，将参数校验逻辑前置到反序列化阶段，避免非法请求进入业务处理流程。这种设计将验证规则从业务代码中剥离，使接口契约更加清晰，同时保证校验逻辑与 Proto 定义同步更新，减少运行时错误和维护成本。_

Sources: [buf.gen.yaml](buf.gen.yaml#L14-L18)

## 生成代码结构

```
api/proto/gen/
├── client/v1/
│   ├── notification.pb.go          # 消息类型定义
│   ├── notification.pb.validate.go # 参数验证逻辑
│   └── notification_grpc.pb.go     # gRPC 服务骨架
├── notification/v1/
│   ├── notification.pb.go
│   ├── notification.pb.validate.go
│   └── notification_grpc.pb.go
├── config/v1/
│   └── ...
└── helloworld/v1/
    └── ...
```

生成代码按业务域和版本号组织，每个 Proto 文件对应三个生成文件：`.pb.go` 包含所有消息类型的 Go 定义，每个 message 转化为一个 struct，配有完整的字段访问器、JSON 标签和序列化方法；`.pb.validate.go` 提供 `Validate() error` 方法实现，包含字段验证规则的完整逻辑，支持递归验证嵌套消息；`_grpc.pb.go` 生成服务端和客户端的基础代码，服务端一边定义 `Unimplemented*Server` 结构体包含所有方法的默认实现（返回未实现错误），客户端一侧生成 `*Client` 结构体提供完整的 gRPC 调用封装。开发者通过组合 `Unimplemented*Server` 并重写业务方法来实现具体服务，无需关心序列化、网络传输等底层细节。_

Sources: [gen/ directory](api/proto/gen)

## 服务实现集成

在服务实现层，Go 代码通过组合生成的 `Unimplemented*Server` 结构体并重写业务方法来完成接口实现，这种方式确保新增接口方法时现有代码不会编译失败，为服务的渐进式演进提供保障。生成的客户端代码封装了完整的 gRPC 调用逻辑，包括连接管理、请求序列化、响应反序列化和错误处理，调用方只需创建连接并实例化客户端即可发起请求。项目在 Makefile 中定义了 `buf generate` 的自动化脚本，每次 Proto 文件变更后，开发者执行 `make proto` 即可重新生成所有代码，保证生成代码与接口定义的一致性。生成的代码被纳入版本控制，允许开发者在 IDE 中直接跳转到定义位置，提升调试效率和代码可读性。_

Sources: [Grpc Server](internal/api/grpc)

## 开发者工作流

开发者在修改或新增接口时遵循标准工作流：首先在 `api/proto` 对应业务域下创建或修改 Proto 文件，定义消息结构和服务方法；然后执行 `buf lint` 检查语法和风格问题，修正所有警告；接着执行 `buf breaking` 确保变更不会破坏现有客户端；最后运行 `buf generate` 重新生成 Go 代码。生成完成后，服务端开发者在 `internal/api/grpc` 目录下实现新增的方法，客户端开发者可以直接使用新生成的客户端调用接口。整个流程通过 CI/CD 集成自动化，任何 Proto 变更都会触发验证和生成步骤，确保代码仓库始终保持可编译状态。_这种工作流将接口定义作为编码的起点，强制团队先设计契约再编写实现，显著降低了分布式系统中的接口不一致风险。_

Sources: [Makefile](Makefile)

## 参考阅读

- [HTTP 接口：RESTful API 设计](26-http-jie-kou-restful-api-she-ji)：了解平台如何同时暴露 HTTP API，实现 gRPC 与 HTTP 的双协议支持
- [服务治理：注册发现与负载均衡](16-fu-wu-zhi-li-zhu-ce-fa-xian-yu-fu-zai-jun-heng)：探索 gRPC 服务如何在分布式环境中实现服务发现与负载均衡
- [安全机制：Token 鉴权与接口版本控制](13-an-quan-ji-zhi-token-jian-quan-yu-jie-kou-ban-ben-kong-zhi)：学习如何在 gRPC 拦截器中实现统一鉴权机制