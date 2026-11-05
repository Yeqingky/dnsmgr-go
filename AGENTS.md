# AGENTS.md

## 项目概览

dnsmgr-go 是 netcccyun/dnsmgr 的 Go 重写版本。后端使用 Go 标准库 HTTP 与 PostgreSQL, 前端使用 React 与 shadcn/ui, 构建产物通过 `go:embed` 内嵌到单个二进制。

## 目录结构

- `cmd/dnsmgr/`: 程序入口、优雅关闭、初始管理员创建。
- `internal/api/`: HTTP 路由、中间件、处理器。
- `internal/auth/`: 密码哈希、会话、API Key 认证。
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
- 业务配置存储在 `settings` 表, 通过 `internal/settings` 读取。仅数据库连接、监听地址和首次启动管理员属于环境变量。
- 认证同时支持会话 Cookie 与 `X-API-Key` 请求头。
- 管理员角色为 `0`, 普通用户为 `1`。普通用户只能访问 `permissions` 表中授权的域名和子域名。
- 解析记录实时调用平台 API, 不存本地表。任何记录写操作都必须校验记录名属于域名, 普通用户还必须校验在授权子域范围内。
- 写操作通过 `store.AddLog` 记录日志。
- 新增表或字段必须添加新的迁移文件, 不修改已应用的迁移。
- 数据库操作统一经过 `internal/store`。
- 错误响应格式为 `{"error": "消息"}`。

## DNS 平台扩展

1. 在 `internal/dnsprovider` 实现 `Provider` 接口。
2. 在 `NewRegistry` 中注册 `Meta` 与构造函数。
3. `Meta.Fields` 同时驱动账号表单和配置字段过滤, 密钥字段标记 `Secret: true`。
4. 账号配置在接口响应中必须脱敏, 更新时空值表示保留原值。

## 前端约定

- 使用 pnpm, 组件优先复用 `web/src/components/ui` 中的 shadcn/ui 组件。
- 图标统一使用 `lucide-react`。
- API 调用集中在 `web/src/lib/api.ts`, 不直接使用 `fetch`。
- 数据请求使用 TanStack Query, 写操作后使相关 query key 失效。
- 页面组件使用命名导出, 除仪表盘与登录页外按路由懒加载。
- 布局为左侧固定侧边栏与右侧内容区, 移动端折叠为抽屉。
- 权限控制同时依赖后端校验与前端根据角色隐藏入口。
- 会计操作等共享文案放在 `web/src/lib` 下的常量中。

## 构建与发布

- 前端构建输出目录固定为 `internal/webui/dist`, 该目录除 `.gitkeep` 外不提交。
- Docker 镜像同时包含前端与后端, 多阶段构建顺序为 pnpm 构建、Go 编译、scratch 运行。
- 发布工作流位于 `.forgejo/workflows/releases.yml`, 镜像推送至 `ghcr.io/yeqingky/dnsmgr-go`。
- 版本标签使用 `v*`, 预发布段落写入 `CHANGELOG.md` 顶部。
