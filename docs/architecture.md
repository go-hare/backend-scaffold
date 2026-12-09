# 网关与 RPC 的职责

模板把 HTTP、安全边界和业务实现分开。一个 Go module 生成两个独立进程，服务之间使用 Thrift RPC。

## 请求路径

```text
HTTP 请求
  gateway/router
  pkg/middleware 的 request_id 与 JWT
  gateway/handlers/item 或 gateway/handlers/demo
  gateway/rpc 的 Kitex client
  kitex_gen/demo/demoservice
  services/demo/service
  services/demo/logic/item 与 dto
  services/demo/dao/item
  内存 map 或 Postgres
```

`gateway/main.go` 通过 `pkg/boot` 初始化日志、Tracing、Kitex client options 和 Hertz，再构造 item 与 demo Handler 并交给 router。`pkg/response` 统一提供 HTTP Envelope、成功响应、错误映射与写回，供 Handler、router、JWT 和 Hertz 启动层复用。`services/demo/cmd/main.go` 在 Postgres 模式调用 `boot.InitDB`，将数据库资源接口传给 `dao.Init` 组装 Store，将 `Database.Ping` 交给内部探针，再注入 item Logic 并注册生成服务。main 持有并关闭 Database，不操作 GORM 或 SQL 连接池。内存模式不初始化数据库，探针不产生数据库依赖。业务代码没有包级可变 client、配置或 Store。所有配置和默认值见 [公共启动层参考](bootstrap.md)。

## 数据与状态所有权

`gateway/handlers/item/request.go` 定义 HTTP 的 `CreateRequest`、`UpdateRequest`、`GetRequest` 和 `DeleteRequest`，四个 Handler 都调用 `pkg/request.BindAndValidate`。公共入口按 `Content-Type` 选择绑定方式，不按 HTTP 方法分支。正文非空且类型为 `application/json` 或 `application/*+json` 时，用 `json.Valid` 检查完整 JSON，再调用 Hertz `BindJSON` 和 `BindPath`。其他请求交给 Hertz `Bind` 处理原生 query、path、urlencoded 和 multipart 标签；无正文请求即使携带 JSON 类型头也可绑定 query 和路径参数，必填参数由标签校验控制。所有模式最后执行 `Validate`。媒体类型支持大小写和合法参数，格式损坏时返回参数错误。`boot.NewHertz` 配置 JSON 拒绝未知字段。绑定和标签校验失败统一返回 400/`INVALID_ARGUMENT`，公开文案为「请求参数无效」，由 Handler 通过 `response.Reply` 写回。路径 ID 使用 `path:"id" json:"-"`，以路由参数为准。query 不能补充或覆盖 Create/Update 的 JSON 名称。HTTP Request 不复用业务 DTO，名称和 UUID 的业务校验仍在 Logic。

`services/demo/logic/item/dto` 定义独立的 Create、Get、Update、Delete 请求和 `ItemResponse{ID string, Name string}`。List 直接返回响应列表。Service 把 Thrift 参数转成 DTO，再把 DTO 响应转回 Thrift。Service 不依赖持久化 Model。

`services/demo/logic/item/service.go` 定义 DTO 签名的 `Logic` 接口，`New` 返回接口，内部 `logic` 实现持有 `item.Store`。Service 依赖这个业务接口并实现 Kitex 生成的 `DemoService` 接口。Logic 创建 UUID、规范化 UUID，并统一处理名称 trim、非空和长度边界。Logic 将 DTO 转为 `model.Item{ID string, Name string}` 后调用 DAO，再将读回的 Model 转为 DTO。DAO 不重复业务校验。

`services/demo/dao/item.Store` 只使用 Model 声明 Create、Get、List、Update 和 Delete。`MemoryStore` 独占带锁 map，读取列表时复制值，再按 ID 排序。调用者修改返回值不会改变存储。`PostgresStore` 使用相同接口，通过 GORM 操作 `items` 表。建表由手动 SQL 负责。两个 Store 都把缺失记录映射为领域未找到错误。

`services/demo/dao/init.go` 接收 driver 和已初始化的 `boot.Database` 接口，只组装 `Stores{Items item.Store}`。未知 driver 或 Postgres 缺少 Database 时返回错误。`boot.InitDB` 复用 `boot.OpenPostgres`，返回具有 GORM、Ping 和 Close 方法的 `Database` 接口，内部实现持有同一个 GORM 与 SQL 连接池。DAO 不建连、不关闭数据库，模块 Store 不配置连接池。DTO、Model 和 Stores 保持结构体。

领域规则只有 `service -> logic/item -> dao/item` 这一条入口。没有通用仓储或动态业务 registry。新增业务保持显式构造和依赖传递。构建产物跟随进程，分别位于 `gateway/bin/`、`services/demo/bin/` 和 `cmd/devtoken/bin/`。

## 协议与错误

`idl/demo.thrift` 是 RPC 协议来源。`make gen` 用 Kitex v0.16.3 和 thriftgo v0.4.5 重建 `kitex_gen/`。生成的 Go 字段使用 `Id` 和 `RequestId`，领域层保持 `ID`。

`pkg/errno.Error` 使用 `Status{Code, Message, Reason, Metadata}`，Code 是 HTTP 状态，Reason 是稳定的业务标识。Error 在进程内保留 cause、Is/As 和 gRPC Status 转换。HTTP/gRPC 状态转换使用本仓库的 `pkg/status`，gRPC 错误类型使用官方 `codes` 和 `status` 包。

Service 直接返回 Logic 的 `errno.Error`。Error 实现 Kitex 官方 `BizStatusErrorIface`，Code 与 Message 使用官方业务状态字段，Reason 与 JSON 编码的 Metadata 分开写入 BizExtra。Metadata 中的 `reason` 键完整保留，cause 不跨网络。公共服务端 middleware 把普通内部错误遮蔽为 500、`INTERNAL_SERVER_ERROR` 和安全文案，cause 只保留在服务端进程，不把原始错误文本写入新增日志。

`gateway/rpc.New` 直接构造生成客户端。所有通过 `boot.KitexClientOptions` 或 `KitexClientOptionsFrom` 创建的客户端都接入公共错误处理。客户端读取 Invocation 业务状态，再通过 `errno.FromError` 恢复完整业务字段，并复制 Metadata。明确限流转为 503、`RATE_LIMITED`。Kitex 网络、超时、断路和发现故障转为 503、`SERVICE_UNAVAILABLE`，保留本地 cause。普通未知错误保持 500。SDK 在用户 middleware 外产生的超时故障仍可保留原始类型，应用通过同一个 `errno.FromError` 入口转换。已有 `errno.Error` 保留，成功返回实际 nil。各服务不再声明业务 IDL 异常或编写逐方法错误包装。

`pkg/response.ErrorResponse` 先调用 `errno.FromError`，之后只读取 `errno.Error`，协议分类由统一入口负责。普通未知错误安全返回 500、`INTERNAL_SERVER_ERROR` 和服务内部错误文案。响应不公开 Metadata 或 cause，内部 500 和非法 Code 使用安全文案。404 保留业务提供的非空 Message 与 Reason；仅在 Message 为空时使用「资源不存在」，Reason 为空时使用 `NOT_FOUND`。

| 场景 | HTTP 状态 | JSON code | JSON reason |
| --- | --- | --- | --- |
| 成功 | 200 | 200 | 省略 |
| 参数无效 | 400 | 400 | INVALID_ARGUMENT |
| 未认证 | 401 | 401 | UNAUTHORIZED |
| 记录或路由不存在 | 404 | 404 | NOT_FOUND |
| 请求方法不支持 | 405 | 405 | METHOD_NOT_ALLOWED |
| 业务执行出现内部错误 | 500 | 500 | INTERNAL_SERVER_ERROR |
| RPC 不可用或超时 | 503 | 503 | SERVICE_UNAVAILABLE |
| RPC 明确拒绝超额请求 | 503 | 503 | RATE_LIMITED |

成功 envelope 为 `{"code":200,"msg":"OK","data":...}`。错误返回 `code`、`msg` 和 `reason`。所有应用层使用 `errno.Error`，HTTP 层按 Code 输出状态。公共客户端保留可配置失败重试能力。网关 CRUD 默认设置 `rpc.disable-failure-retry: true`，避免写操作被重放。QPS 拒绝保留兼容纯 Framed 的专属 Thrift application exception 线信号，公共客户端将其恢复为统一 errno。

## 安全与日志

JWT 只在网关验证。`pkg/middleware/http.go` 限定 HS256、要求有效过期时间和非空 subject。`JWT_SECRET` 来自环境，不读取 YAML。`cmd/devtoken` 是本地工具，不提供 HTTP 登录接口。内部 RPC 不增加 JWT。

网关为每个 HTTP 请求生成 UUID，覆盖调用方提供的 `X-Request-ID`，并在响应中返回。网关用持久 metainfo 写入 `request_id`。Kitex TTHeader 与双方的 metainfo handler 将该值传到 RPC。`Ping` 返回收到的值，因此 smoke 可以检查真正跨进程的传播。

日志使用共享 zap，将 hlog、klog 和 slog 接到相同等级、编码和输出位置。HTTP 完成日志包含 `request_id`、方法、路径、状态和已验证的 JWT subject。RPC 完成日志包含 `request_id`、方法和执行结果。默认不记录请求正文。身份只取自 JWT，`X-User-ID` 不参与认证。

## 配置与发现

各进程通过 `-c` 加载 YAML。`pkg/boot/config.go` 拒绝未知字段、多文档、错误端口和不符合要求的 JWT 密钥。配置库只返回 error，由 main 决定退出。

默认 Consul 关闭。网关直连 `127.0.0.1:8810`，不访问远程配置。启用 Consul 后，demo 使用 Kitex registry 注册，网关使用 resolver 按 `rpc.name` 发现。HTTP 注册、健康实例发现、ACL token 和广告地址由 `pkg/boot/consul.go` 统一处理。Hertz 使用主动 HTTP 检查，Kitex 使用 TCP 检查。

Postgres 仅在 `storage.driver: postgres` 时打开。DSN 从 `DATABASE_DSN` 与可选 `DATABASE_DIRECT_DSN` 读取。公共层禁用 statement cache、配置连接池并安装不展开 SQL 参数的 GORM Tracing。初始化失败不会把 DSN 或底层数据库详情写入应用错误。

## 进程与资源退出

公共生命周期函数监听 `os.Interrupt` 和 `SIGTERM`。网关停止接收 HTTP 并等待 Hertz 退出。demo 的公共 exit signal 通知 Kitex 退出，Kitex 管理注册器注销。main 在 RPC 退出后依次关闭内部 health listener、Database 和 Tracing closer，最后关闭日志文件。Database 的内部实现关闭它持有的 SQL 连接池。默认内存模式没有数据库资源。Windows go-net 的连接退出补齐 `OnInactive`，释放探针与被拒连接占用的连接配额。

Kitex v0.16.3 标准生成的 `demoservice.Client` 接口没有公开 `Close`。模板不添加生成器扩展，不使用断言、反射或 `unsafe` 穿透封装。网关进程退出时由操作系统回收其 RPC 连接。Consul resolver 同样没有在这里额外暴露可关闭资源。main 只关闭依赖公开支持的资源。

Smoke 在 Unix 发送 `SIGTERM`，超时后强制终止。Windows 的 Go `os.Process.Signal(os.Interrupt)` 不支持对子进程发送控制台中断，smoke 因此直接使用 `Kill` 并等待回收。Windows smoke 证明退出与清理，不能证明优雅关闭过程。

## 探针与验证边界

`/api/health` 和 `/ready` 只检查网关进程能否响应。它们不会查询数据库、Consul 或下游。`/ready` 明确返回 `scope: process`。`/v1/demo/ping` 是公开的真实 RPC 连通性检查。Ping 不访问 Store，因此也不证明数据库可用。

RPC 另外提供配置在 `health.addr` 的内部探针。`/api/health` 检查探针 listener，`/ready` 随 Kitex 启停变化；Postgres 模式还执行限时数据库 ping。它不承载业务 HTTP，也不改变网关进程探针的含义。

`scripts/smoke/main.go` 拥有整个测试运行的两个进程、临时配置与日志。它用隔离端口和随机密钥运行，所有返回分支都通过 defer 回收已启动进程。日志和配置保留在输出的临时目录，不保存密钥。

当前实际运行覆盖内存 Store 和本地直连。Postgres、Consul 与 Docker 的实际运行仍未验证。启动方式和验证命令见 [README](../README.md)。
