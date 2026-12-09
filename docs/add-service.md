# 新增一个 RPC 服务

以下步骤沿用 demo 的显式构造方式，为一个独立领域增加 RPC 和 HTTP 入口。命令从模板根目录执行。

## 定义领域与协议

1. 写出新领域的类型、主要读写操作和状态所有者。只保留业务实际需要的字段。
2. 在 `idl/` 新建 Thrift 文件。使用独立 Go namespace 和服务名，声明明确的业务异常。不要用错误文本承载错误类型。
3. 安装 [README](../README.md) 指定版本的生成器，再执行标准生成命令。以下命令假设文件名为 `catalog.thrift`。

	```bash
	kitex -module "$(go list -m)" idl/catalog.thrift
	```

4. 将该命令加入 `Makefile` 的 `gen` 目标。再次执行 `make gen`，确认已生成文件内容不变。不要修改 `kitex_gen/` 或添加生成器扩展模板。

## 实现唯一的业务入口

1. 创建 `services/catalog/model`，定义领域类型。
2. 创建 `services/catalog/dao`，定义这个领域的最小 Store 接口。按访问方式选择 map、索引或数据库结构，不复制通用 CRUD 框架。
3. 创建 `services/catalog/logic`。构造函数接收 Store。业务校验只在这里执行；DAO 只负责存取。
4. 创建 `services/catalog/service`，实现生成接口。把领域错误转为新 IDL 声明的业务异常，隐藏内部错误详情。
5. 为校验边界、读回、失败后的状态和列表顺序添加测试。并发 Store 的测试通过公共方法观察结果。

## 组装与配置

1. 创建 `services/catalog/config` 和 `services/catalog/resources/config.example.yaml`。复用 `pkg/boot` 加载和校验；库中不调用 `os.Exit`。
2. 创建 `services/catalog/cmd/main.go`。由 main 构造并持有 Store、Logic、Service 和 Kitex server，接收中断信号并关闭公开可关闭的资源。
3. 为服务配置独立监听端口和唯一服务名。默认关闭外部发现，先使用本地直连跑通。
4. 在 `gateway/config` 中声明新的 RPC 配置。main 创建新的生成客户端，把它显式传入对应 Handler，不使用全局 client 或动态 registry。
5. 在 `gateway/handlers` 和 `gateway/router` 中添加 HTTP 入口。受保护的入口使用现有 JWT 中间件。成功继续使用 `code:200`，错误按类型映射到 HTTP 状态。
6. 新客户端与服务端都配置 TTHeader metainfo handler 和 RPC 日志中间件，保持 `request_id` 传播。不要把 JWT 校验复制到内部服务。

## 证明新入口能工作

1. 更新 `Makefile` 的构建目标。运行以下检查。

	```bash
	go test ./...
	go vet ./...
	make build
	```

2. 扩展 `scripts/smoke`。由同一个运行持有新进程和日志，使用临时配置与空闲端口，所有失败分支都清理进程。
3. 运行真实 HTTP 到新 RPC 的请求，检查读回、业务失败、身份拒绝和下游退出后的响应。只通过编译不能证明路由已连接新服务。
4. 增加 Dockerfile target、Compose 服务和容器配置。健康检查只使用最终镜像包含的工具。启用数据库时提供手动 SQL，禁止启动自动迁移。
5. 更新 README 中的启动命令、依赖和验证范围。尚未运行的外部依赖明确写为未验证。
