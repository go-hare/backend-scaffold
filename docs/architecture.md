# 网关与 RPC 的职责

模板把 HTTP、安全边界和业务实现分开。一个 Go module 生成两个独立进程，服务之间使用 Thrift RPC。

## 请求路径

```text
HTTP 请求
  gateway/router
  pkg/middleware 的 request_id 与 JWT
  gateway/handlers
  gateway/rpc 的 Kitex client
  kitex_gen/demo/demoservice
  services/demo/service
  services/demo/logic
  services/demo/dao
  内存 map 或 Postgres
```

`gateway/main.go` 通过 `pkg/boot` 初始化日志、Tracing、Kitex client options 和 Hertz，再显式注入 Handler。`services/demo/cmd/main.go` 调用公共层打开数据库、启动内部探针与构造 Kitex options，然后组装 Store、Logic 和生成 Service。main 拥有这些资源，DAO 只接收 `*gorm.DB`。业务代码没有包级可变 client、配置或 Store。所有配置和默认值见 [公共启动层参考](bootstrap.md)。

## 数据与状态所有权

领域数据只有 `model.Item{ID string, Name string}`。`services/demo/logic/items.go` 创建 UUID、规范化 UUID，并统一处理名称 trim、非空和长度边界。DAO 不重复业务校验。

`dao.Store` 只声明 Item 的 Create、Get、List、Update 和 Delete。`MemoryStore` 独占带锁 map，读取列表时复制值，再按 ID 排序。调用者修改返回值不会改变存储。`PostgresStore` 使用相同接口，通过 GORM 操作 `items` 表。建表由手动 SQL 负责。两个 Store 都把缺失记录映射为领域未找到错误。

领域规则只有 `service -> logic -> dao` 这一条入口。没有通用仓储或动态业务 registry。新增业务保持显式构造和依赖传递。

## 协议与错误

`idl/demo.thrift` 是 RPC 协议来源。`make gen` 用 Kitex v0.16.3 和 thriftgo v0.4.5 重建 `kitex_gen/`。生成的 Go 字段使用 `Id` 和 `RequestId`，领域层保持 `ID`。

Service 把 `pkg/errno.Error` 转为 IDL 声明的 `BusinessError`。非领域错误只传出内部错误码，不透传数据库或底层错误文本。网关使用 `errors.As` 判断业务异常类型，不解析 `err.Error()`。

| 场景 | HTTP 状态 | JSON code |
| --- | --- | --- |
| 成功 | 200 | 200 |
| 参数无效 | 400 | 40001 |
| 未认证 | 401 | 40101 |
| 记录或路由不存在 | 404 | 40401 |
| 业务执行出现内部错误 | 500 | 50001 |
| RPC 不可用或超时 | 503 | 50301 |
| RPC 明确拒绝超额请求 | 503 | 42901 |

成功 envelope 为 `{"code":200,"msg":"OK","data":...}`。错误也返回 `code` 和 `msg`。领域错误按 IDL 声明的业务异常映射到 HTTP 状态。公共客户端保留可配置失败重试能力。网关 CRUD 默认设置 `rpc.disable-failure-retry: true`，避免写操作被重放。QPS 拒绝使用专属 Thrift application exception，与领域 `BusinessError` 分开。

## 安全与日志

JWT 只在网关验证。`pkg/middleware/http.go` 限定 HS256、要求有效过期时间和非空 subject。`JWT_SECRET` 来自环境，不读取 YAML。`cmd/devtoken` 是本地工具，不提供 HTTP 登录接口。内部 RPC 不增加 JWT。

网关为每个 HTTP 请求生成 UUID，覆盖调用方提供的 `X-Request-ID`，并在响应中返回。网关用持久 metainfo 写入 `request_id`。Kitex TTHeader 与双方的 metainfo handler 将该值传到 RPC。`Ping` 返回收到的值，因此 smoke 可以检查真正跨进程的传播。

日志使用共享 zap，将 hlog、klog 和 slog 接到相同等级、编码和输出位置。HTTP 完成日志包含 `request_id`、方法、路径、状态和已验证的 JWT subject。RPC 完成日志包含 `request_id`、方法和执行结果。默认不记录请求正文。身份只取自 JWT，`X-User-ID` 不参与认证。

## 配置与发现

各进程通过 `-c` 加载 YAML。`pkg/boot/config.go` 拒绝未知字段、多文档、错误端口和不符合要求的 JWT 密钥。配置库只返回 error，由 main 决定退出。

默认 Consul 关闭。网关直连 `127.0.0.1:8810`，不访问远程配置。启用 Consul 后，demo 使用 Kitex registry 注册，网关使用 resolver 按 `rpc.name` 发现。HTTP 注册、健康实例发现、ACL token 和广告地址由 `pkg/boot/consul.go` 统一处理。Hertz 使用主动 HTTP 检查，Kitex 使用 TCP 检查。

Postgres 仅在 `storage.driver: postgres` 时打开。DSN 从 `DATABASE_DSN` 与可选 `DATABASE_DIRECT_DSN` 读取。公共层禁用 statement cache、配置连接池并安装不展开 SQL 参数的 GORM Tracing。初始化失败不会把 DSN 或底层数据库详情写入应用错误。

## 进程与资源退出

公共生命周期函数监听 `os.Interrupt` 和 `SIGTERM`。网关停止接收 HTTP 并等待 Hertz 退出。demo 的公共 exit signal 通知 Kitex 退出，Kitex 管理注册器注销。Postgres 连接池、内部 health listener 和 Tracing closer 由 main 关闭，最后关闭日志文件。默认的内存 Store 无需关闭。Windows go-net 的连接退出补齐 `OnInactive`，释放探针与被拒连接占用的连接配额。

Kitex v0.16.3 标准生成的 `demoservice.Client` 接口没有公开 `Close`。模板不添加生成器扩展，不使用断言、反射或 `unsafe` 穿透封装。网关进程退出时由操作系统回收其 RPC 连接。Consul resolver 同样没有在这里额外暴露可关闭资源。main 只关闭依赖公开支持的资源。

Smoke 在 Unix 发送 `SIGTERM`，超时后强制终止。Windows 的 Go `os.Process.Signal(os.Interrupt)` 不支持对子进程发送控制台中断，smoke 因此直接使用 `Kill` 并等待回收。Windows smoke 证明退出与清理，不能证明优雅关闭过程。

## 探针与验证边界

`/api/health` 和 `/ready` 只检查网关进程能否响应。它们不会查询数据库、Consul 或下游。`/ready` 明确返回 `scope: process`。`/v1/demo/ping` 是公开的真实 RPC 连通性检查。Ping 不访问 Store，因此也不证明数据库可用。

RPC 另外提供配置在 `health.addr` 的内部探针。`/api/health` 检查探针 listener，`/ready` 随 Kitex 启停变化；Postgres 模式还执行限时数据库 ping。它不承载业务 HTTP，也不改变网关进程探针的含义。

`scripts/smoke/main.go` 拥有整个测试运行的两个进程、临时配置与日志。它用隔离端口和随机密钥运行，所有返回分支都通过 defer 回收已启动进程。日志和配置保留在输出的临时目录，不保存密钥。

当前实际运行覆盖内存 Store 和本地直连。Postgres、Consul 与 Docker 的实际运行仍未验证。启动方式和验证命令见 [README](../README.md)。
