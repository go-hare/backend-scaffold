# 新增一个 RPC 服务

以下步骤沿用 demo 的显式构造方式，为一个独立领域增加 RPC 和 HTTP 入口。命令从模板根目录执行。

## 定义领域与协议

1. 写出新领域的类型、主要读写操作和状态所有者。只保留业务实际需要的字段。
2. 在 `idl/` 新建 Thrift 文件，使用独立 Go namespace 和服务名。业务错误统一使用 `pkg/errno.Error`，通过 Kitex 官方业务状态传递，不声明第二套 IDL 业务异常。
3. 安装 [README](../README.md) 指定版本的生成器，再执行标准生成命令。以下命令假设文件名为 `catalog.thrift`。

	```bash
	kitex -module "$(go list -m)" idl/catalog.thrift
	```

4. 将该命令加入 `Makefile` 的 `gen` 目标。再次执行 `make gen`，确认已生成文件内容不变。不要修改 `kitex_gen/` 或添加生成器扩展模板。

## 实现唯一的业务入口

1. 创建 `services/catalog/model`，定义持久化类型。
2. 按业务模块创建 `services/catalog/dao/product`，定义只使用 Model 的最小 Store 接口。按访问方式选择 map、索引或数据库结构，不复制通用 CRUD 框架。
3. 创建 `services/catalog/logic/product/dto`，定义独立的请求和响应类型。创建 `logic/product` 业务接口与内部实现。构造函数接收模块 Store 接口并返回业务接口。业务方法接收和返回 DTO，在内部转换 Model。业务校验只在这里执行；DAO 只负责存取。
4. 创建 `services/catalog/service/product.go`，依赖业务接口，实现生成接口与 DTO 的转换，直接返回 Logic 的错误。公共服务端 middleware 负责遮蔽普通内部错误。Service 不导入 Model。
5. 为校验边界、读回、失败后的状态和列表顺序添加测试。并发 Store 的测试通过公共方法观察结果。

## 组装与配置

1. 创建 `services/catalog/config` 和 `services/catalog/resources/config.example.yaml`。组合 `boot.ProcessConf`、`RPCConf`、`RegistryConf`、`DatabaseConf`、`LogConf` 和可选 `JaegerConf`。`process` 只配置进程名称和模式，`rpc.addr` 是唯一业务监听地址。网关的 HTTP 监听继续使用 `ServerConf`。复用严格加载与校验，库中只返回 error。
2. 创建服务级 `dao/init.go`，接收已创建的 `boot.Database` 资源接口并组装各模块 Store。DAO 不接数据库配置、不建连、不关闭数据库，模块 PostgresStore 只执行 SQL。
3. 创建 `services/catalog/cmd/main.go`。先初始化公共日志与 Tracing，需要 Postgres 时用有界 context 调用 `boot.InitDB` 并持有返回的 Database 接口。把资源传给 `dao.Init`，将模块 Store 注入 Logic，再注册 Service。用 `boot.StartRPCHealth` 接收 `Database.Ping`，内存模式不添加数据库依赖。用 `boot.KitexServerOptionsFrom` 和 `boot.ContextExitSignal` 组合服务。main 在 RPC 返回后依次关闭 health、Database、Tracing 和日志。
4. 为服务配置独立监听端口和唯一 `rpc.name`。默认关闭外部发现，先使用本地直连跑通。
5. 在 `gateway/config` 中声明新的 RPC 配置。`gateway/rpc` 调用 `boot.KitexClientOptionsFrom` 后直接构造生成客户端，再显式传入 Handler。公共客户端 middleware 从 Invocation 读取业务状态，通过 `errno.FromError` 恢复 Code、Reason、Message 与 Metadata。SDK 超时等框架故障也由同一个入口转换，HTTP `response.Reply` 已接入该入口。明确限流转为 503/`RATE_LIMITED`，Kitex 网络、超时、断路和发现故障转为 503/`SERVICE_UNAVAILABLE`。普通未知错误保持 500。使用生成客户端原有参数和 `callopt.Option`，涉及写入时关闭自动失败重试，不编写逐方法包装器。
6. 在 `gateway/handlers/product` 中添加 HTTP 入口，在同包 `request.go` 定义 HTTP Request，不复用业务 DTO。有入参的 Handler 统一调用 `request.BindAndValidate(c, &req)`。公共入口按 `Content-Type` 绑定。正文非空且类型为 `application/json` 或 `application/*+json` 时，检查完整 JSON 后调用 Hertz `BindJSON` 和 `BindPath`；其他请求调用原生 `Bind`，支持 query、path、urlencoded 和 multipart。无正文请求即使携带 JSON 类型头也不强制解码 JSON，必填参数由标签校验控制，最后统一执行 `Validate`。媒体类型支持大小写和合法参数，格式损坏时返回参数错误。公共 `boot.NewHertz` 已配置 JSON 拒绝未知字段。路由 ID 标注 `path:"id" json:"-"`，读取参数声明 `query` 标签，结构校验声明 `vd` 标签。绑定和标签校验失败统一返回 400/`INVALID_ARGUMENT` 与「请求参数无效」，Handler 用 `response.Reply` 写回后立即返回。业务校验保留在 Logic。main 显式构造模块 Handler 并传给 `gateway/router` 注册。HTTP 响应复用 `pkg/response`，用 `Reply` 写回结果或错误，受保护的入口使用现有 JWT 中间件。成功继续使用 `code:200`。公共响应包先调用 `errno.FromError`，之后只读取 `errno.Error`，普通错误安全返回 500。404 保留业务非空 Message 与 Reason，空值分别补「资源不存在」和 `NOT_FOUND`。公开 Message 只放可展示给调用方的业务文案，内部详情放 Metadata 或 cause。协议分类集中在 `errno.FromError`。
7. 复用公共 options 提供的 TTHeader、metainfo、日志和 Tracing，保持 `request_id` 传播。不要在调用方复制框架参数或在内部服务增加 JWT。配置详情见 [公共启动层参考](bootstrap.md)。

## 证明新入口能工作

1. 更新 `Makefile` 的构建目标，将新进程输出到 `services/catalog/bin/catalog`。Docker builder 和 COPY 使用相同目录，ignore 排除各层 bin。运行以下检查。

	```bash
	go test ./...
	go vet ./...
	make check
	make build
	```

2. 扩展 `scripts/smoke`。由同一个运行持有新进程和日志，使用临时配置与空闲端口，所有失败分支都清理进程。
3. 运行真实 HTTP 到新 RPC 的请求，检查读回、业务失败、身份拒绝和下游退出后的响应。只通过编译不能证明路由已连接新服务。
4. 增加 Dockerfile target、Compose 服务和容器配置。健康检查只使用最终镜像包含的工具。启用数据库时提供手动 SQL，禁止启动自动迁移。
5. 更新 README 中的启动命令、依赖和验证范围。尚未运行的外部依赖明确写为未验证。
