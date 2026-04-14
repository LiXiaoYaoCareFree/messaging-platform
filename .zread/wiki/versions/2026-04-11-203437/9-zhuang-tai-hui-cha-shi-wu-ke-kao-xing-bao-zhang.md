事务消息机制通过预发送与确认机制解决了分布式事务中的最终一致性问题，但不可避免地存在业务方未及时确认或网络故障导致状态不一致的风险。状态回查作为事务可靠性的最后一道防线，通过定时扫描未确认的事务消息并主动查询业务方状态，确保消息不会丢失或永久悬挂。本节深入剖析状态回查的设计原理、实现机制与高可用保障策略。

## 状态机模型：事务生命周期的状态转换

事务通知实体在生命周期中经历严格的状态转换，每个状态代表事务处理的不同阶段。系统定义了四种核心状态：**PREPARE**（准备发送）表示消息已预发送但等待业务方确认，**COMMIT**（提交）表示业务方已确认可以发送，**CANCEL**（取消）表示业务方主动取消发送，**FAIL**（失败）表示经过多次回查后仍无法确认最终状态。

状态转换遵循单向不可逆原则：PREPARE 状态只能转换为 COMMIT、CANCEL 或 FAIL 三种终态，一旦进入终态便不再改变。这种设计避免了状态回溯带来的复杂性，同时通过 FAIL 状态记录异常情况，为后续人工介入或补偿机制提供依据。状态字段定义为字符串类型便于调试和日志追踪，同时通过常量约束确保类型安全。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L28-L47)

## 回查机制设计：主动探测与重试策略

当事务消息长时间处于 PREPARE 状态时，回查任务主动向业务方查询事务执行结果。回查机制的核心在于**平衡探测频率与系统负载**：探测过频会压垮业务方接口，探测过稀则延迟问题发现。系统通过 CheckCount 字段记录回查次数，NextCheckTime 字段计算下次回查时间戳，将重试策略编码为时间间隔序列。

回查任务的调度采用拉取模式：定期扫描 NextCheckTime 小于当前时间且状态为 PREPARE 的记录，批量获取待回查事务。Repository 层提供 FindCheckBack 方法支持分页查询，通过 offset 和 limit 参数控制批次大小，避免一次性加载过多数据导致内存溢出。查询结果转换为领域对象列表后，交给上层服务处理回查逻辑。

Sources: [tx_notification.go](internal/repository/tx_notification.go#L45-L69)

## 重试策略：指数退避与可配置策略

回查时间间隔的计算委托给独立的重试策略模块，通过 RetryPolicy 配置灵活调整退避算法。策略支持指数退避、固定间隔、线性增长等多种模式，业务方可根据自身 SLA 要求配置合适的重试参数。当 CheckCount 达到最大重试次数时，nextCheckBackTime 方法返回失败标识，事务状态流转为 FAIL 终态。

重试策略的抽象设计将计算逻辑与业务逻辑解耦：TxNotification 实体通过 nextCheckBackTime 方法调用 retry 包，传入当前重试次数获取下次间隔时间。这种设计使得策略可独立测试、可动态替换，同时通过领域方法的封装保证状态转换的原子性——调用 SetNextCheckBackTimeAndStatus 方法时，NextCheckTime 和 Status 字段同步更新，避免出现中间状态。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L31-L45)

## 数据访问层：Repository 模式的职责划分

事务通知的持久化操作通过 Repository 接口抽象，定义了 Create、FindCheckBack、UpdateStatus、UpdateCheckStatus 四个核心方法。Repository 层负责领域对象与数据对象的转换，隔离底层存储实现细节：Create 方法将领域对象转换为 DAO 实体并调用 DAO 层的 Prepare 方法，FindCheckBack 方法查询结果后批量转换为领域对象列表。

状态更新操作分为两类：UpdateStatus 针对单条记录，通过 bizID 和 key 定位并更新状态；UpdateCheckStatus 针对批量回查结果，接收事务通知列表批量更新。这种设计区分了业务方主动确认（单条操作）与系统回查扫描（批量操作）两种场景，通过不同的接口语义表达业务意图。Repository 实现中所有转换逻辑集中在 toDomain、toDao、toEntity 三个私有方法，便于统一维护字段映射关系。

Sources: [tx_notification.go](internal/repository/tx_notification.go#L12-L28)

## 回查任务调度：定时扫描与事件驱动

检查回查任务（check_back_task 及 v2 版本）承担定时扫描职责，通过周期性调度触发回查逻辑。任务首先调用 FindCheckBack 获取待处理事务列表，然后逐条调用业务方的状态查询接口，根据返回结果提交确认、取消或递增回查次数并设置下次检查时间。整个流程设计为幂等操作：同一条事务即使被多次扫描，状态转换逻辑保证结果一致。

任务的实现演进到 v2 版本体现了性能优化思路：可能引入了批量处理、并发查询、错误隔离等机制。发送超时任务（sending_timeout_task）与回查任务协同工作，前者监控已发送消息的超时状态，后者处理未确认消息的悬挂问题，两者共同覆盖事务消息生命周期的异常场景。这种职责分离的设计使每个任务聚焦单一职责，便于独立测试和调优。

Sources: [notification](internal/service/notification) 目录结构

## 可靠性保障：异常处理与故障恢复

状态回查作为最终一致性保障机制，自身必须具备高可用特性。任务执行过程中可能遇到业务方服务不可用、网络超时、数据库连接失败等异常，系统通过以下策略保障可靠性：**重试隔离**——单条记录回查失败不影响其他记录处理；**检查点机制**——每次成功处理后更新检查时间，任务重启后从断点继续；**失败标记**——达到重试上限后标记 FAIL 状态，避免无限重试消耗资源。

Repository 层的 UpdateCheckStatus 方法支持批量更新，即使在部分失败的情况下也能保证已处理记录的状态正确持久化。这种设计承认分布式系统的不确定性：通过最终一致性语义而非强一致性事务保证状态收敛。结合[故障转移：容错机制与降级方案](17-gu-zhang-zhuan-yi-rong-cuo-ji-zhi-yu-jiang-ji-fang-an)中的熔断降级策略，状态回查在业务方持续故障时可主动降级为标记失败或人工介入模式。

Sources: [tx_notification.go](internal/repository/tx_notification.go#L68-L79)

## 监控与可观测性：回查效率与成功率

回查机制的有效性依赖完善的监控体系：CheckCount 分布反映业务方确认延迟情况，NEXTCheckTime 延迟统计揭示任务调度效率，PREPARE 状态存量告警提示潜在悬挂风险。系统通过指标采集层收集各状态事务数量、回查成功率、平均回查次数等核心指标，结合[监控体系：指标采集与告警配置](23-jian-kong-ti-xi-zhi-biao-cai-ji-yu-gao-jing-pei-zhi)中的告警规则，当回查失败率超过阈值或 PREPARE 状态堆积时触发告警。

日志追踪方面，每次回查操作记录事务 ID、业务方标识、回查次数、业务方响应结果、耗时等关键信息。结合[性能追踪：分布式链路与日志分析](24-xing-neng-zhui-zong-fen-bu-shi-lian-lu-yu-ri-zhi-fen-xi)中的链路追踪能力，可快速定位回查延迟根因：是业务方接口慢、网络抖动还是重试策略配置不当。监控数据的持续分析为优化回查间隔、调整最大重试次数提供决策依据。

Sources: [tx_notification.go](internal/domain/tx_notification.go#L1-L66)

## 配置管理与动态调整

重试策略通过配置中心管理，支持运行时动态调整。TxnConfig 结构包含了业务方级别的重试策略配置，通过 RetryPolicy 字段传递给领域对象的计算方法。这种设计使得运维人员可根据业务方 SLA 变化灵活调整：对于高优先级业务方缩短重试间隔快速发现问题，对于容忍度高的业务方延长间隔降低系统压力。配置热更新机制确保无需重启服务即可生效新的重试参数。