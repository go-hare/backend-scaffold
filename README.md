# 独立后端模板

这个模板用 Hertz 提供 HTTP 网关，用 Kitex 提供内部 RPC。默认使用内存存储和本地直连，只需 Go 1.26.5 即可启动。`make` 用于快捷命令；HTTP 示例使用 `curl`。

## 用作新项目

1. 将此目录复制到新项目目录。模板的运行和构建不依赖其他仓库。
2. 设置自己的模块名，例如 `go mod edit -module example.com/your-project`。将所有手写 Go 文件的导入前缀和 `Makefile` 中的 `-module` 参数从 `example.com/backend-scaffold` 替换为新模块名。生成代码通过下一步重建。
3. 安装下文指定版本的生成器，运行 `make gen`、`go mod tidy`、`go test ./...` 和 `go run ./scripts/smoke`，确认新模块可以独立运行。

## 启动本地服务

以下命令从模板根目录执行。Shell 示例使用 Bash，Windows 可使用 Git Bash。

1. 安装依赖并构建。

	```bash
	go mod download
	make build
	```

	构建产物为 `gateway/bin/gateway`、`services/demo/bin/demo` 和 `cmd/devtoken/bin/devtoken`。Windows 文件名带 `.exe`。构建使用 `-buildvcs=false`，不要求目录已经初始化 Git。

2. 在第一个终端启动 RPC 服务。

	```bash
	go run -buildvcs=false ./services/demo/cmd -c services/demo/resources/config.example.yaml
	```

	服务监听 `127.0.0.1:8810`。内存数据随进程退出丢失。

3. 在第二个终端生成随机密钥并启动网关。

	```bash
	export JWT_SECRET="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
	go run -buildvcs=false ./gateway -c gateway/resources/config.example.yaml
	```

	网关监听 `127.0.0.1:7900`。密钥只从 `JWT_SECRET` 读取。空值、短值、重复字符和已知示例值会使启动失败。不要把密钥提交到配置或 Git。

	PowerShell 7 可以这样生成同样的环境变量。

	```powershell
	$env:JWT_SECRET = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
	go run -buildvcs=false ./gateway -c gateway/resources/config.example.yaml
	```

4. 在第三个终端检查公开探针。

	```bash
	curl -sS http://127.0.0.1:7900/api/health
	curl -sS http://127.0.0.1:7900/ready
	curl -sS http://127.0.0.1:7900/v1/demo/ping
	```

	前两个接口只表示网关进程可响应。`/ready` 的 `data.scope` 为 `process`。`/v1/demo/ping` 实际调用 Kitex，成功时返回 `pong` 和 RPC 收到的 `request_id`。下游不可用时返回 HTTP 503。

5. 复制第二个终端的 `JWT_SECRET` 到调用终端，或停止网关后在同一终端生成 token，再启动网关。只在本机终端间传递密钥。

	```bash
	TOKEN="$(go run -buildvcs=false ./cmd/devtoken -sub local-user -ttl 1h)"
	curl -sS -X POST http://127.0.0.1:7900/v1/items \
	  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
	  -d '{"name":"第一条记录"}'
	curl -sS http://127.0.0.1:7900/v1/items -H "Authorization: Bearer $TOKEN"
	```

	创建响应中的 `data.id` 是服务端生成的 UUID。将 `ITEM_ID` 替换为该值。

	```bash
	ITEM_ID='替换为data.id'
	curl -sS "http://127.0.0.1:7900/v1/items/$ITEM_ID" -H "Authorization: Bearer $TOKEN"
	curl -sS -X PUT "http://127.0.0.1:7900/v1/items/$ITEM_ID" \
	  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
	  -d '{"name":"更新后的记录"}'
	curl -sS -X DELETE "http://127.0.0.1:7900/v1/items/$ITEM_ID" -H "Authorization: Bearer $TOKEN"
	```

	`devtoken` 只生成本地测试 JWT。模板没有登录或 HTTP 签发接口。名称去除首尾空白后须为 1 到 100 个 Unicode 字符。

6. 在运行服务的终端按 `Ctrl+C` 停止进程。

## 检查与重新生成

```bash
go test ./...
go vet ./...
make check
make test
make build
make smoke
# 与 make smoke 相同
go run ./scripts/smoke
```

Smoke 自动构建并启动独立网关和 RPC 进程。它分配临时端口、临时配置和随机测试密钥，不连接外部服务。它检查探针、真实 RPC、`request_id`、JWT 拒绝、CRUD 读回、非法输入、删除后 404，以及下游退出后 503。每次运行打印保留的日志目录。正常结束和出错都清理子进程。Windows 使用 `Kill` 回收子进程，因此该 smoke 不证明 Windows 控制台优雅退出。

生成代码已包含在 `kitex_gen/`，普通构建无需安装生成器。修改 IDL 时安装固定版本后再生成。

```bash
go install github.com/cloudwego/kitex/tool/cmd/kitex@v0.16.3
go install github.com/cloudwego/thriftgo@v0.4.5
make gen
```

确保 `go env GOPATH` 对应的 `bin` 目录位于 `PATH`。`make gen` 只执行标准 `kitex -module example.com/backend-scaffold idl/demo.thrift`，不使用扩展模板。生成文件不得手工修改。

## 使用容器

先设置 `JWT_SECRET`，再启动默认的两个进程。

```bash
docker compose up --build -d
docker compose logs -f
```

容器中的网关监听 `0.0.0.0:7900`，主机仅映射到 `127.0.0.1:7900`。RPC 只在 Compose 网络中开放。镜像不包含密钥。健康检查使用 Alpine 自带的 `wget`。网关检查进程探针，RPC 检查内部 `8811/ready`。RPC readiness 随 Kitex 启停变化，Postgres 模式还检查数据库。

停止容器。

```bash
docker compose down
```

## 启用 Postgres

Compose 覆盖文件会启动 Postgres，并将 demo 切换到 GORM 存储。先通过环境设置随机数据库密码。

```bash
export POSTGRES_PASSWORD="$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')"
docker compose -f compose.yaml -f compose.postgres.yaml up --build -d
```

建表 SQL 位于 `services/demo/model/sql/demo.sql`。Postgres 官方入口只在空数据卷初始化时执行它。现有数据库必须由你手动应用 SQL；应用启动不运行 `AutoMigrate`。命名卷 `demo-postgres` 会保留数据，普通 `down` 不删除它。

使用已有 Postgres 时，复制 `services/demo/resources/config.example.yaml`，将 `storage.driver` 改为 `postgres`，再设置 `DATABASE_DSN`。DSN 格式如下，密码用你的实际值替换。

```text
host=127.0.0.1 port=5432 user=demo password=<password> dbname=demo sslmode=disable
```

先用 `psql` 应用建表 SQL，再以 `-c` 指向复制的 YAML。不要把 DSN 写入版本库。`sslmode=disable` 只适合此处的本地开发网络。

## 启用 Consul

准备可访问的 Consul 实例。在网关和 demo 的配置中设置 `registry.enable: true`、同一个 `registry.address` 和匹配的 `rpc.name`。用 `-c` 指向这两份配置后先启动 demo，再启动网关。ACL token 使用 `CONSUL_HTTP_TOKEN`，也兼容 `CONSUL_TOKEN`。

启用后，demo 注册 RPC 地址，网关按 `rpc.name` 发现地址。网关也注册自身 HTTP 地址。`rpc.discovery: false` 可以单独关闭客户端发现，不改变服务注册。容器或跨主机设置可访问的 `rpc.advertise-addr` 和 `server.advertise-addr`。`registry.check-interval-seconds` 配置主动探测周期，默认 HTTP 为 10s、RPC TCP 为 5s。默认 Compose 未部署 Consul。

## 已验证范围

本机已运行 `go test ./...`、`go vet ./...`、`make build`、标准生成代码一致性检查和 `go run ./scripts/smoke`。真实进程验证覆盖内存存储与本地 RPC 直连。

本机没有 Docker，Dockerfile 和 Compose 没有实跑。Postgres 和 Consul 没有可用实例，未验证真实连接、数据库读写、服务注册与发现。

公共启动能力统一在 `pkg/boot`。配置样例覆盖 HTTP 请求体、RPC QPS/连接数、失败重试开关、数据库池、内部探针和日志。`config.observability.yaml` 额外展示 Jaeger collector。日志统一接入 zap，支持 JSON/console 编码、console/file/both 输出与文件轮转。未配置 `GOMEMLIMIT` 时使用有效 cgroup 上限的 80%。

阅读 [公共启动层参考](docs/bootstrap.md) 查全部配置、默认值和资源所有权。阅读 [架构说明](docs/architecture.md) 了解依赖和错误边界。按 [新增服务步骤](docs/add-service.md) 扩展模板。
