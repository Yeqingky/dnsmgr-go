# AGENTS.md

## 项目概览

dnsmgr-go 是 netcccyun/dnsmgr 的 Go 重写版本。后端使用 Go 标准库 HTTP 与 PostgreSQL, 前端使用 React 与 shadcn/ui, 构建产物通过 `go:embed` 内嵌到单个二进制。

## 目录结构

- `cmd/dnsmgr/`: 程序入口、优雅关闭、初始化 Token 生成与输出。
- `internal/api/`: HTTP 路由、中间件、处理器。
- `internal/auth/`: 密码哈希、会话、API Key 认证。
- `internal/clientip/`: 客户端 IP 请求头解析与候选来源枚举。
- `internal/config/`: 启动参数。
- `internal/db/`: 连接池与迁移执行器。
- `internal/db/migrations/`: 按文件名顺序执行的 SQL 迁移。
- `internal/dnsprovider/`: DNS 平台接口、注册表与 Cloudflare 实现。
- `internal/settings/`: 数据库设置缓存。
- `internal/store/`: PostgreSQL 数据访问。
- `internal/webui/`: 前端静态资源嵌入与 SPA 回退。
- `web/`: React 前端源码, 构建输出到 `internal/webui/dist`。
- `docker-compose.yml`: 使用 GHCR 镜像部署。
- `docker-compose-dev.yml`: 本地构建镜像部署。

## 常用命令

```sh
go build ./...
go test ./...
go vet ./...
```

```sh
cd web
pnpm install
pnpm build
pnpm dev
```

```sh
docker compose -f docker-compose-dev.yml up -d --build
```

## 后端约定

- 路由使用 Go 1.22 以上的 `http.ServeMux` 方法模式, 不使用第三方框架。
- 所有 API 位于 `/api`, 未匹配路径返回 JSON 错误。
- 业务配置存储在 `settings` 表, 通过 `internal/settings` 读取。仅数据库连接和监听地址属于环境变量。
- 不通过环境变量创建账号。无管理员时启动日志输出初始化 Token, 前端调用 `/api/auth/setup` 创建首个管理员, 创建成功后 Token 立即失效。
- 认证同时支持会话 Cookie 与 `X-API-Key` 请求头。
- 客户端 IP 统一通过 `internal/clientip` 解析, 来源由设置项 `client_ip_source` 决定; 日志、会话、登录限流使用同一来源。`GET /api/settings/client-ip-sources` 返回当前请求中携带有效 IP 的 `REMOTE_ADDR` 与 `HTTP_*` 请求头。
- 管理员角色为 `0`, 普通用户为 `1`。普通用户只能访问 `permissions` 表中授权的域名和子域名。
- 解析记录实时调用平台 API, 不存本地表。任何记录写操作都必须校验记录名属于域名, 普通用户还必须校验在授权子域范围内。
- 写操作通过 `store.AddLog` 记录日志。
- 新增表或字段必须添加新的迁移文件, 不修改已应用的迁移。
- 数据库操作统一经过 `internal/store`。
- 错误响应格式为 `{"error": "消息"}`。

## DNS 平台扩展

1. 每个平台一个文件: `internal/dnsprovider/<type>.go`, 同时提供 `Meta`、构造函数和 `Provider` 实现。
2. 在 `NewRegistry` 中注册 `Meta` 与构造函数。
3. `Meta.Fields` 同时驱动账号表单和配置字段过滤, 密钥字段标记 `Secret: true`。
4. 账号配置在接口响应中必须脱敏, 更新时空值表示保留原值。
5. `Record.Name` 统一使用完整记录名, 平台返回相对名时必须转换; 写入时再转换回平台要求的格式。
6. `Record.ID` 对没有服务端 ID 的平台使用可逆编码, 编码内容必须包含更新和删除所需的全部信息。
7. 列表接口内部完成全部分页, 不把分页参数暴露给前端。
8. 每个驱动至少提供一个 `httptest` 单元测试, 覆盖列表、写入请求格式和签名/认证。

已实现平台:

| type | 平台 | 文件 |
| --- | --- | --- |
| `cloudflare` | Cloudflare | `cloudflare.go` |
| `aliyun` | 阿里云 DNS | `aliyun.go` |
| `aliyunesa` | 阿里云 ESA | `aliyunesa.go` |
| `dnspod` | DNSPod | `dnspod.go` |
| `tencenteo` | 腾讯云 EdgeOne | `tencenteo.go` |
| `huawei` | 华为云 DNS | `huawei.go` |
| `baidu` | 百度云 DNS | `baidu.go` |
| `huoshan` | 火山引擎 DNS | `huoshan.go` |
| `jdcloud` | 京东云 DNS | `jdcloud.go` |
| `qingcloud` | 青云 DNS | `qingcloud.go` |
| `west` | 西部数码 | `west.go` |
| `bt` | 宝塔域名 | `bt.go` |
| `dnsla` | DNSLA | `dnsla.go` |
| `spaceship` | Spaceship | `spaceship.go` |
| `namesilo` | NameSilo | `namesilo.go` |
| `henet` | HE.net DNS | `henet.go` |
| `aws` | AWS Route 53 | `aws.go` |
| `powerdns` | PowerDNS | `powerdns.go` |
| `technitium` | Technitium DNS | `technitium.go` |
| `dynv6` | dynv6 | `dynv6.go` |
| `dnsmgr` | 彩虹聚合 DNS | `dnsmgr.go` |
| `goedge` | GoEdge | `goedge.go` |

## 前端约定

- 使用 pnpm, 组件优先复用 `web/src/components/ui` 中的 shadcn/ui 组件。
- 图标统一使用 `lucide-react`。
- API 调用集中在 `web/src/lib/api.ts`, 不直接使用 `fetch`。
- 数据请求使用 TanStack Query, 写操作后使相关 query key 失效。
- 页面组件使用命名导出, 除仪表盘与登录页外按路由懒加载。
- 布局为左侧固定侧边栏与右侧内容区, 移动端折叠为抽屉。
- 主题支持跟随系统、暗色、亮色三种模式, 选择结果存储在 localStorage 的 `dnsmgr-theme`。
- 系统设置使用顶部标签页分组, 基础设置与用户会话各自独立保存。
- 权限控制同时依赖后端校验与前端根据角色隐藏入口。
- 会计操作等共享文案放在 `web/src/lib` 下的常量中。

## 构建与发布

- 前端构建输出目录固定为 `internal/webui/dist`, 该目录除 `.gitkeep` 外不提交。
- Docker 镜像同时包含前端与后端, 多阶段构建顺序为 pnpm 构建、Go 编译、scratch 运行。
- 发布工作流位于 `.forgejo/workflows/releases.yml`, 镜像推送至 `ghcr.io/yeqingky/dnsmgr-go`。
- 版本标签使用 `v*`, 预发布段落写入 `CHANGELOG.md` 顶部。
