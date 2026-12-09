# 公共启动层参考

`pkg/boot` 集中管理 Hertz、Kitex、Consul、数据库、日志、Tracing 和进程生命周期。进程入口组合配置、服务级 Stores、Logic 和生成服务。main 调用 `boot.InitDB` 并持有返回的 Database 资源接口。DAO 只装配 Store，模块 DAO 接收已打开的 `*gorm.DB`，只执行 SQL，不创建连接或修改连接池。

## 文件与职责

| 文件 | 职责 |
| --- | --- |
| `config.go` | 共享配置类型、严格 YAML 加载、默认值、环境密钥与参数校验 |
| `hertz.go` | HTTP 参数、请求 ID、日志、Tracing、recovery、进程探针和 HTTP 注册 |
| `kitex.go` | RPC server/client options、TTHeader、metainfo、超时、重试和服务发现 |
| `kitex_limit.go` | 解码后的 QPS 拒绝，返回专属 Thrift application exception |
| `kitex_gonet.go` | Windows go-net 连接退出时补齐 `OnInactive`，释放连接配额 |
| `consul.go` | Consul ACL、healthy HTTP 实例发现、HTTP 注册注销、Kitex registry/resolver、广告地址 |
| `rpc_health.go` | 内部 RPC liveness/readiness、数据库限时检查和 listener 退出 |
| `db.go` | Database 资源接口、GORM/Postgres 建连、池参数、SQL 日志和无参数 Tracing |
| `log.go` | 日志配置与 cgroup 软内存上限 |
| `tracer.go` | Jaeger 显式或环境配置、global tracer 初始化和 flush closer |
| `lifecycle.go` | 进程信号、Kitex exit signal、Hertz 运行和关闭 |

`pkg/log` 将 hlog、klog、slog 接到同一 zap 日志器。`pkg/middleware` 提供经过验证的身份上下文、RPC 日志和有界正文格式化。默认不记录 HTTP 或 RPC 请求正文。`pkg/bound` 采样 CPU，超过 80% 时仅告警。`pkg/tracing` 兼容未启用追踪的调用方发送的空 Binary 头。

## 配置字段与默认值

所有进程通过 `-c <yaml>` 加载配置。未知字段、多份 YAML 文档和错误类型会导致启动失败。配置库返回 error，不退出进程。环境密钥字段不能写入 YAML。

### HTTP server

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `server.name` | `gateway` | 网关日志与 Tracing 的进程名称 |
| `server.addr` | 网关 `127.0.0.1:7900` | HTTP 监听地址。RPC 监听使用 `rpc.addr` |
| `server.advertise-addr` | 从监听地址和本机非回环 IPv4 推导 | HTTP 注册地址。容器或跨主机可显式指定 |
| `server.mode` | `release` | 未配置日志等级或编码时，release 使用 info 与 JSON，其余模式使用 debug 与 console |
| `server.max-request-body-bytes` | `33554432` | HTTP 请求体上限，即 32 MiB。0 使用默认值，最大为 2147483647 |

HTTP 读写超时为 0，以支持流式响应。keepalive 空闲超时为 2 分钟。客户端断开会取消请求上下文。recovery 返回 HTTP 500、`code:500` 和 `reason:INTERNAL_SERVER_ERROR`，响应不包含 panic 值。网关 `/ready` 返回 `data.scope:process`，只证明当前进程可响应。

### RPC 进程

RPC 进程使用 `ProcessConf`，只接受 `process.name` 和 `process.mode`，默认分别为 `demo` 和 `release`。它们控制日志和 Tracing。监听地址唯一来自 `rpc.addr`。严格 YAML 拒绝 RPC 进程中的 `server` 配置或 `process.addr` 等无作用字段。

### RPC

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `rpc.name` | `demo-rpc` | 注册和发现使用的服务名 |
| `rpc.addr` | `127.0.0.1:8810` | 服务监听地址或客户端直连目标 |
| `rpc.advertise-addr` | 从监听地址和本机 IPv4 推导 | RPC 注册地址 |
| `rpc.discovery` | 未配置，继承 `registry.enable` | 只覆盖客户端发现，不改变服务注册 |
| `rpc.max-qps` | 未配置为 1000 | 显式 0 关闭 QPS 限制。负数及大于 2147483647 的值被拒绝 |
| `rpc.max-connections` | 1000 | 服务端并发连接上限，配置 0 使用默认值 |
| `rpc.timeout-ms` | 300000 | 公共客户端 RPC 超时。网关样例显式设为 2000 |
| `rpc.connect-timeout-ms` | 2000 | 客户端连接超时 |
| `rpc.disable-failure-retry` | 公共 API 为 false，网关 CRUD 为 true | true 关闭失败重试。非幂等操作应保持关闭 |

HTTP、RPC 和内部探针监听接受 `:port` 与通配主机。客户端直连的 `:port` 归一化为 `127.0.0.1:port`；直连目标与广告地址拒绝通配主机。服务发现显式为 true 时，即使 `registry.enable` 为 false，也必须提供有效的 Consul 地址。

双方使用 TTHeaderFramed 与 metainfo handler。所有应用层使用 `errno.Error`，Service 直接返回 Logic 错误。Error 实现 Kitex 官方业务状态接口，公共 boot 选项注册通用错误处理，生成客户端的业务错误恢复为 errno。Code、Message、Reason 与 Metadata 跨 RPC 保留，cause 只保留在各自进程。普通内部错误由服务端遮蔽为 500/`INTERNAL_SERVER_ERROR`。

`errno.FromError` 是唯一转换入口。QPS 拒绝发生在解码后、业务调用前，保留兼容 Framed 与 TTHeaderFramed 的专属线信号，统一转换为 503/`RATE_LIMITED`，允许 `errno.IsRPCRateLimited` 沿 cause 识别。Kitex 网络、超时、断路和发现故障转换为 503/`SERVICE_UNAVAILABLE`，普通未知错误保持 500。SDK 在用户 middleware 外产生的超时可以保留原始类型，应用通过同一个入口转换。`gateway/rpc.New` 只构造生成客户端。`pkg/response` 先调用 `errno.FromError`，再按 errno 字段输出 HTTP 状态与 JSON，普通未知错误安全返回 500。连接仍可复用，恢复额度后请求可成功。限流错误不授权重放结果未知的写操作。

10 的倍数额度使用 100ms 补充周期，其余额度使用 1s，避免整数截断减少额度。CPU 超过 80% 仅记录告警，不关闭传输连接。

### Consul

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `registry.enable` | false | 注册开关与客户端发现的继承值 |
| `registry.type` | `consul` | 启用时只接受 Consul |
| `registry.address` | 样例为 `127.0.0.1:8500` | Consul agent 地址，支持 `host:port` 和 HTTP(S) URL |
| `registry.check-interval-seconds` | 0 | 0 使用 HTTP 10s、Kitex TCP 5s。正数覆盖相应检查周期 |

HTTP 注册主动探测 `GET /api/health`，不是 TTL 心跳。HTTP 与 TCP 检查超时均为 5s，持续 critical 1m 后注销。HTTP registry 对相同实例重复注册和注销保持幂等，不增加额外注册或延迟 goroutine。

`RunHertz` 在真实 listener 启动后注册。取消进程 context 会取消进行中的 Consul 注册请求；启动失败关闭 listener，并清理可能已经写入的实例。HTTP 注销请求最长等待 5s，失败向调用方返回 error。

ACL 优先读取 `CONSUL_HTTP_TOKEN`，其次读取 `CONSUL_TOKEN`。HTTP resolver 只查询 healthy 节点，优先使用 service address，缺失时使用 node address。网关启用注册后也注册自身 HTTP listener。广告地址必须能被调用方和 Consul agent 访问。

### RPC 内部探针

`health.addr` 留空时不启动。样例为本机 `127.0.0.1:8811`，容器内为 `0.0.0.0:8811`。它只提供内部探针，不提供业务 HTTP。

`GET /api/health` 检查探针 listener 存活。`GET /ready` 在 Kitex 实际启动后转为就绪，并在 Kitex 关闭时清除。Postgres 模式每次 readiness 使用最长 1s 的 `PingContext`，数据库异常只影响 readiness。内存模式不伪造数据库依赖。进程拥有返回的 stop 函数，退出时关闭 health listener。

### 数据库

| 字段或环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `DATABASE_DSN` | 空 | Postgres 模式必填，YAML 不接受 DSN |
| `DATABASE_DIRECT_DSN` | 空 | 可选会话级直连 DSN。`EffectiveDirectDSN()` 留空回退主 DSN |
| `database.max-open-conns` | demo 为 10 | 最大连接数，0 保留连接池当前设置 |
| `database.max-idle-conns` | demo 为 2 | 最大空闲连接数，只有正数修改，0 保留连接池当前设置 |
| `database.conn-max-idle-seconds` | 0 | 0 保留当前空闲寿命 |
| `database.conn-max-lifetime-seconds` | demo 为 1800 | 总寿命扩展配置，只有正数修改，0 保留当前设置 |
| `database.sql-log-level` | demo 为 `warn`，公共层为 `info` | `silent`、`error`、`warn`、`info` |

连接池参数不得为负数。设置最大连接数时，空闲数不能超过它。`boot.InitDB(ctx, DatabaseConf)` 返回 `Database` 接口，包含 `GORM() *gorm.DB`、`Ping(context.Context) error` 和 `Close() error`。内部实现复用 `boot.OpenPostgres`，初始化失败关闭连接池。GORM、Ping 和 Close 使用同一个池。main 持有并关闭资源接口，将它传给 `dao.Init` 装配模块 Store。DAO 不接数据库配置、不建连、不关闭或重新配置连接池。

DSN 未声明 `default_query_exec_mode` 时，公共层追加 `exec`，禁用 pgx statement cache。显式执行模式保留。GORM 关闭 `PrepareStmt` 和默认事务。SQL 日志超过 16 KiB 时在 UTF-8 字符边界保留有界首尾，慢 SQL 阈值为 200ms。GORM span 保留 SQL 占位符，不展开参数。表结构由手动 SQL 管理，启动不运行迁移。

### 日志

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `log.output` | `console` | `console`、`file`、`both` |
| `log.encoding` | 按 mode 推导 | `json` 或 `console`，样例显式设为 JSON |
| `log.level` | 按 mode 推导 | `debug`、`info`、`warn`、`error` |
| `log.path` | 空 | file 或 both 必填 |
| `log.max-size` | 100 | 单个文件上限，单位 MiB |
| `log.max-age` | 7 | 备份保留天数 |
| `log.max-backups` | 5 | 备份数量 |
| `log.compress` | false | 压缩轮转备份 |

`klog.SetLevel` 更新共享 zap 阈值，hlog、klog、slog 和公共日志立即使用新等级。`klog.SetOutput` 更换 klog 输出时保留当前等级。

上下文键包括 request、trace、user、workspace、session、call 和 env ID。HTTP 入口生成新的 request ID，覆盖外部同名 header。用户身份只来自已验证 JWT。RPC 通过持久 metainfo 传播这些日志字段。通用正文格式化限制为 2 KiB，并保留 UTF-8 边界；默认请求摘要不调用正文格式化。

未设置 `GOMEMLIMIT` 时，初始化日志读取 cgroup v1 或 v2 内存限制，取其 80% 设置 Go 软内存上限。`max`、小于 128 MiB 或大于等于 1 TiB 的值被忽略。显式 `GOMEMLIMIT` 优先。

### Jaeger

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `jaeger.endpoint` | 无 | 显式配置时必须为绝对 HTTP(S) collector URL |
| `jaeger.sampler-type` | `const` | 留空时同时使用 param 1 |
| `jaeger.sampler-param` | 1 或所填值 | 指定 sampler 时，显式 0 保留 |

没有 YAML 配置时使用 Jaeger 标准环境配置。没有 `JAEGER_*` 环境变量时保持当前 tracer。显式 YAML 配置不受 `JAEGER_DISABLED` 等环境设置覆盖。`config.observability.yaml` 展示本地 collector 配置。HTTP 根 span、Kitex client/server span 和 GORM span 共享调用上下文。配置只在进程初始化时安装 global tracer。

## 资源所有权与能力范围

main 拥有配置、Logic、Stores、可选 Database、health stop 函数和 Tracing closer。先初始化日志和 Tracing，再根据服务配置决定是否用有界 context 调用 `boot.InitDB`。main 将 Database 接口交给 DAO 装配，自己保留探针与关闭职责。关闭服务后依次关闭 health listener、Database 和 tracer，最后关闭日志。内存模式不初始化数据库，boot 不定义服务的存储驱动枚举。Kitex 标准生成 client 没有公开 `Close`，连接随所属进程退出回收。

公共层保留注册、发现、超时、重试开关、限流、CPU 告警、连接回收、健康检查、池配置、日志轮转和追踪能力。专家接口、工具方法、微信方法、JS 节点预算、工作流本地诊断和事务诊断属于具体业务，没有进入模板。原领域 `Item`、`Store`、JWT CRUD 和声明式业务错误保持原契约。

## 验证入口与边界

运行 `go test -count=1 ./...` 检查真实本地 HTTP、RPC、连接回收、限流恢复、重试次数、健康状态、日志和 collector。Consul 使用本机 `httptest` 验证真实客户端的 HTTP 协议，Jaeger 使用本机 collector 解码导出的 Thrift 批次。GORM 参数检查使用本机 dry-run，不证明 PostgreSQL 真实运行。

设置隔离数据库 `SCAFFOLD_TEST_PG_DSN` 后，运行 `go test -count=1 ./pkg/boot -run TestPostgresIntegration -v` 验证真实建连与读回。未设置时明确跳过。`go run ./scripts/smoke` 启动独立网关和 RPC 进程验证业务。`make check` 执行公共初始化边界检查和 vet，防止初始化重新散落到 main、RPC client 或 DAO。

Docker、真实 Consul agent 和 PostgreSQL 部署需要在具备这些依赖的环境另行执行。协议模拟、dry-run 和 Linux 交叉编译都不代表部署实跑。
