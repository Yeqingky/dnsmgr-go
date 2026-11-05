# dnsmgr-go

基于 [netcccyun/dnsmgr](https://github.com/netcccyun/dnsmgr) 的 Go 重写版本。后端使用 Go, 前端使用 React 与 shadcn/ui, 前端构建产物内嵌到单个可执行文件中。

## 功能

- 多用户管理, 按域名和子域名分配解析权限。
- DNS 平台账号管理, 已适配 Cloudflare、阿里云 DNS、阿里云 ESA、DNSPod、腾讯云 EdgeOne、华为云 DNS、百度云 DNS、火山引擎 DNS、京东云 DNS、青云 DNS、西部数码、宝塔域名、DNSLA、Spaceship、NameSilo、HE.net、AWS Route 53、PowerDNS、Technitium、dynv6、彩虹聚合 DNS、GoEdge。
- 域名与解析记录管理, 记录直接读写平台 API, 不落本地库。
- 操作日志与 API Key 接口。
- 站点名称、会话有效期、Secure Cookie 等配置存储在数据库, 在后台设置页修改。

## 技术栈

- 后端: Go, 标准库 `net/http`, pgx, PostgreSQL。
- 前端: React 19, TypeScript, Vite, Tailwind CSS v4, shadcn/ui, Lucide, TanStack Query。
- 包管理: pnpm。
- 部署: Docker Compose, 镜像发布到 GHCR。

## 部署

```sh
docker compose up -d
```

访问 `http://127.0.0.1:8081`。首次启动会创建管理员 `admin`, 初始密码输出在容器日志中:

```sh
docker logs dnsmgr 2>&1 | grep "initial admin"
```

登录后请在个人设置中修改密码。

`postgres_data` 由 PostgreSQL 容器写入, 需要提前创建并设置权限:

```sh
mkdir -p ./postgres_data
sudo chown 70:70 ./postgres_data && sudo chmod 750 ./postgres_data
```

`docker-compose.yml` 使用 GHCR 镜像, `docker-compose-dev.yml` 使用本地源码构建:

```sh
docker compose -f docker-compose-dev.yml up -d --build
```

## 开发

后端只读取必要的启动参数, 其余配置在数据库:

| 环境变量 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `DNSMGR_DATABASE_URL` | 是 | 无 | PostgreSQL 连接地址 |
| `DNSMGR_ADDR` | 否 | `:8080` | 监听地址 |
| `DNSMGR_ADMIN_USER` | 否 | `admin` | 首次启动创建的管理员用户名 |
| `DNSMGR_ADMIN_PASSWORD` | 否 | 随机生成 | 首次启动创建的管理员密码, 未设置时打印到日志 |

本地开发:

```sh
go run ./cmd/dnsmgr
```

```sh
cd web
pnpm install
pnpm dev
```

Vite 开发服务器默认把 `/api` 代理到 `http://127.0.0.1:8080`, 可通过 `VITE_PROXY_TARGET` 修改。

构建单二进制:

```sh
cd web && pnpm build
cd ..
go build -o bin/dnsmgr ./cmd/dnsmgr
```

前端构建产物输出到 `internal/webui/dist`, 由 `go:embed` 打包。

## API

登录接口使用会话 Cookie。程序化调用使用 API Key:

```sh
curl -H "X-API-Key: <key>" http://127.0.0.1:8080/api/domains
```

API Key 在个人设置中生成, 权限与所属账号一致。

## 扩展 DNS 平台

1. 在 `internal/dnsprovider` 实现 `Provider` 接口。
2. 在 `NewRegistry` 注册平台元数据和构造函数。
3. 账号表单会根据平台元数据自动生成配置字段。

## 许可证

MIT
