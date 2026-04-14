通知平台的监控体系是保障系统稳定性的关键基础设施。本平台采用 **Prometheus + Grafana** 的经典监控组合，通过多层次的指标采集构建了一个从基础设施到业务逻辑的全链路可观测性系统。监控数据覆盖了 gRPC 接口性能、渠道供应商发送质量、数据库操作延迟等核心维度，为运维团队提供实时的系统健康状态视图。

## 监控架构设计

监控体系采用分层采集模式，每个组件独立实现指标埋点逻辑，最终统一注入 Prometheus 指标注册表。这种设计遵循单一职责原则，使得业务开发人员可以在不侵入核心业务逻辑的前提下完成监控能力的接入。整个系统分为三个核心层次：**接口层监控**负责 gRPC 请求的时延与错误统计，**业务层监控**跟踪通知发送的全过程，**数据层监控**记录数据库操作的执行效率。

```
┌─────────────────────────────────────────────────────────────┐
│                    Prometheus Server                         │
│            (指标拉取，5秒间隔，/metrics 端点)                 │
└────────────────────────┬────────────────────────────────────┘
                         │ Pull Metrics
        ┌────────────────┼────────────────┐
        │                │                │
┌───────▼────────┐ ┌─────▼────────┐ ┌────▼──────────┐
│ gRPC Interceptor│ │  Provider    │ │ Database      │
│   Metrics       │ │  Metrics     │ │  Metrics      │
│  (请求级统计)   │ │ (渠道性能)    │ │ (ORM性能)     │
└────────────────┘ └──────────────┘ └───────────────┘
        │                │                │
        └────────────────┴────────────────┘
                         │
                ┌────────▼─────────┐
                │ Prometheus Client│
                │  Metrics Registry│
                └──────────────────┘
```

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L1-L14), [grpc.go](internal/ioc/grpc.go#L1-L48)

## Prometheus 服务配置

Prometheus 服务端采用声明式配置，通过静态服务发现机制精确定位通知平台的 metrics 端点。配置文件中定义了两个关键抓取任务：prometheus 任务监控 Prometheus 自身的运行状态，notification-platform 任务以 5 秒的高频采集间隔拉取业务应用的指标数据。这种配置策略在监控实时性和系统负载之间取得了平衡，确保了关键指标的及时性同时避免了过度采集带来的性能开销。

指标采集路径统一设置为 `/metrics`，这是 Prometheus 客户端库的默认标准路径。通知平台通过 Ego 框架内置的 HTTP 服务端点暴露该路径，Prometheus 通过 `host.docker.internal:9003` 地址访问容器宿主机的监控端点，这种网络配置确保了在 Docker 容器环境下的连通性。

Sources: [prometheus.yml](scripts/prometheus/prometheus.yml#L1-L14)

## gRPC 接口层监控

gRPC 拦截器是接口层监控的核心实现，它采用装饰器模式在不修改业务代码的情况下注入监控逻辑。拦截器通过 **Builder 模式** 初始化三类 Prometheus 指标：`grpc_server_handling_seconds` 摘要指标记录响应时延分布，`grpc_server_requests_total` 计数器跟踪请求总量，`grpc_server_errors_total` 计数器统计失败请求数量。这些指标的标签维度包括 method（RPC 方法名）和 status（响应状态码），支持对系统性能进行多维度的下钻分析。

时延分布指标采用 Summary 类型而非 Histogram 类型，这避免了预定义桶边界的主观性问题。摘要指标配置了四个关键分位数（P50、P90、P99）及其允许误差范围，能够精确反映接口响应时间的统计特性。例如 P99 分位数的允许误差为 0.001，意味着系统可以容忍千分之一的相对误差来换取更高的内存效率，这对于高并发场景下的长期稳定性至关重要。

拦截器在每个 gRPC 调用的生命周期中执行以下操作：首先记录请求开始时间并累加请求计数器，然后调用实际的业务处理器获取响应结果，最后计算处理时延并根据返回状态更新错误计数器和时延摘要。这种"包裹"式的设计确保了无论业务逻辑执行成功与否，监控数据都能被完整采集。

Sources: [metrics.go](internal/api/grpc/interceptor/metrics/metrics.go#L1-L102)

## 渠道供应商业务监控

渠道供应商的监控逻辑通过装饰器模式实现，为每个供应商实例包装上一层透明的指标采集能力。`Provider` 结构体持有三个 Prometheus 指标向量：`provider_send_duration_seconds` 记录发送耗时分布，`provider_send_total` 累计发送总数，`provider_send_status_total` 统计各状态的发送量。这三个指标通过 provider（供应商名称）、channel（通知渠道）、status（发送状态）三个标签维度进行分类，为渠道质量分析和故障诊断提供细粒度的数据支撑。

发送耗时指标采用 Summary 类型并设置了 5 分钟的时间窗口期，这种设计确保监控系统能够快速感知性能劣化趋势。指标配置了四个关键分位数（中位数、P90、P95、P99）及其相应的允许误差，其中 P99 分位数的误差边界为 0.001，能够精确捕捉长尾请求的性能特征。当某个渠道供应商的 P99 时延出现显著上升时，监控系统能够迅速识别并触发告警，为后续的降级或切换操作提供决策依据。

装饰器在 `Send` 方法的执行过程中自动记录指标：在调用底层供应商之前记录开始时间并累加发送计数器，在调用返回后计算实际耗时并根据响应状态更新状态计数器和时延摘要。这种非侵入式的指标采集方式保证了业务逻辑的纯净性，同时为运维团队提供了从供应商维度到渠道维度的全面可观测性。

Sources: [provider.go](internal/service/provider/metrics/provider.go#L1-L116)

## 数据库操作性能监控

数据库监控通过 GORM 插件机制实现，这是 Go 生态系统中 ORM 框架的标准扩展方式。`GormMetricsPlugin` 插件注册了四个 Prometheus 指标：`gorm_requests_total` 记录数据库操作总次数，`gorm_response_time_seconds` 统计操作响应时间分布，`gorm_errors_total` 累计错误发生次数，`gorm_rows_affected` 直方图显示单次操作影响行数分布。这些指标通过 operation（操作类型）和 table（表名）标签区分不同的数据库访问模式，为慢查询分析和索引优化提供数据支撑。

插件初始化过程通过 GORM 的回调机制在数据库操作的各个阶段注入监控逻辑。对于查询、创建、更新、删除、原始 SQL 五类操作，插件分别注册了 `before` 和 `after` 回调函数：`before` 回调记录操作开始时间并累加请求计数器，`after` 回调计算操作耗时并根据执行结果更新错误计数器和时延摘要。这种拦截式的指标采集方式能够无差别地覆盖所有通过 GORM 执行的数据库操作，无需开发者手动添加埋点代码。

响应时间指标采用 Summary 类型并设置了 5 分钟的滑动窗口，配置了 P50、P90、P95、P99 四个分位数边界。影响行数指标采用 Histogram 类型并使用线性桶配置，起始值为 1，桶宽度为 10，共定义 10 个桶。这种配置能够有效识别大范围扫描操作（如 SELECT * 或 UPDATE 不带 WHERE 条件），为数据库性能调优提供了重要的诊断信息。

Sources: [metrics.go](internal/pkg/database/metrics/metrics.go#L1-L200)

## Grafana 可视化配置

Grafana 仪表板配置采用 JSON 格式定义，包含多个面板组成完整的监控视图。"通知平台概览" 仪表板设置了两个核心面板：gRPC 请求量（QPS）面板通过时序图展示各个方法的请求速率变化趋势，gRPC 接口错误率面板通过仪表盘直观显示各方法的错误率百分比。QPS 面板使用 `sum(rate(ego_server_started_total{method=~"$method"}[5m]))` 表达式计算 5 分钟窗口内的请求速率，支持按 method 标签进行分组聚合。

错误率面板通过 `sum(rate(ego_server_handle_total{code!="OK", method=~"$method"}[5m])) by (method) / sum(rate(ego_server_started_total{method=~"$method"}[5m]))` 表达式计算非 OK 状态的请求比率，这个比率直接反映了系统的健康程度。仪表盘配置了四级阈值告警：正常状态（绿色，值范围 0-0.05）、警告状态（黄色，值范围 0.05-0.1）、异常状态（橙色，值范围 0.1-0.2）、严重状态（红色，值范围 0.2-1.0）。当错误率超过 20% 时，仪表盘指针会指向红色区域，为运维人员提供直观的告警提示。

仪表板还配置了图例显示选项，每个面板的图例都会展示最小值、最大值和平均值三个统计量，帮助运维人员快速识别指标的波动范围和历史极值。时序图采用线性插值算法绘制曲线，填充透明度为 10%，在展示趋势变化的同时避免图表过于拥挤，保证了多条曲线叠加显示时的可读性。

Sources: [grafana.json](scripts/prometheus/grafana.json#L1-L200)

## 监控指标分类体系

| 指标类别 | 指标名称 | 指标类型 | 标签维度 | 采集频率 | 用途说明 |
|---------|---------|---------|---------|---------|---------|
| 接口性能 | grpc_server_handling_seconds | Summary | method, status | 实时 | 分析 gRPC 接口响应时延分布 |
| 请求统计 | grpc_server_requests_total | Counter | method | 实时 | 计算 QPS 和请求总量 |
| 错误统计 | grpc_server_errors_total | Counter | method, status | 实时 | 统计失败的 gRPC 请求数量 |
| 渠道性能 | provider_send_duration_seconds | Summary | provider, channel, status | 实时 | 分析渠道发送耗时分布 |
| 渠道统计 | provider_send_total | Counter | provider, channel | 实时 | 计算渠道发送速率和总量 |
| 渠道状态 | provider_send_status_total | Counter | provider, channel, status | 实时 | 统计各状态的通知数量 |
| 数据库性能 | gorm_response_time_seconds | Summary | operation, table, status | 实时 | 分析数据库操作耗时分布 |
| 数据库请求 | gorm_requests_total | Counter | operation, table | 实时 | 统计数据库操作总次数 |
| 数据库错误 | gorm_errors_total | Counter | operation, table, error_type | 实时 | 统计数据库错误发生次数 |
| 影响行数 | gorm_rows_affected | Histogram | operation, table | 实时 | 分析数据库操作影响行数分布 |

指标类型的选择遵循 Prometheus 最佳实践：Counter 类型用于累计计数场景（请求总数、错误总数），Summary 类型用于测量时延分布并自动计算分位数，Histogram 类型用于测量数值分布（如影响行数）并支持跨实例聚合。标签维度的设计保证了指标的可选择性，运维人员可以通过标签过滤和聚合操作，针对特定的方法、渠道或表进行深入分析。

## 监控系统集成与扩展

通知平台的监控体系与 Ego 框架深度集成，通过依赖注入机制完成监控组件的初始化。`InitGrpc` 函数在构建 gRPC 服务器时将 metrics 拦截器注入到拦截器链的首位，确保所有进入的请求都会被监控系统记录。这种设计避免了配置遗漏的风险，开发者在创建新的 RPC 服务时无需关心监控埋点的细节，框架会自动完成指标采集的标准化流程。

监控系统的扩展性体现在指标注册表的全局可用性上。业务开发团队可以通过调用 Prometheus 客户端库的 API 定义新的指标，并使用 `prometheus.MustRegister` 函数将其注册到默认注册表中。这些自定义指标会自动暴露到 `/metrics` 端点，被 Prometheus 服务端采集并存储到时序数据库中。这种松耦合的设计使得监控体系能够随业务需求的演进而灵活扩展，为未来的监控场景预留了充足的能力储备。

在告警配置方面，虽然当前代码库未包含显式的告警规则定义，但 Grafana 仪表盘中的阈值配置为告警规则的构建提供了参考基准。运维团队可以基于现有的指标体系配置 Prometheus Alertmanager，定义基于错误率、时延分位数、请求速率等多维度的告警规则，实现从被动查看到主动告警的监控能力升级。

Sources: [grpc.go](internal/ioc/grpc.go#L30-L48)

## 下一步学习建议

监控指标的采集和可视化是可观测性体系的基础，完整的可观测性还需要链路追踪和日志分析的支撑。建议按照以下顺序深入学习：[性能追踪：分布式链路与日志分析](24-xing-neng-zhui-zong-fen-bu-shi-lian-lu-yu-ri-zhi-fen-xi) 将帮助你理解如何通过 Trace ID 关联分布式系统中的请求链路；[缓存策略：多级缓存与一致性](18-huan-cun-ce-lue-duo-ji-huan-cun-yu-zhi-xing) 和 [限流熔断：高并发下的自我保护](15-xian-liu-rong-duan-gao-bing-fa-xia-de-zi-wo-bao-hu) 将展示如何利用监控数据进行性能优化和故障防御；[部署方案：容器化与编排](28-bu-shu-fang-an-rong-qi-hua-yu-bian-pai) 则会介绍监控体系在生产环境中的部署和运维实践。