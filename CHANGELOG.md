# Changelog

## v0.1.0-rc.1

### 新增

- 初始化 Go 后端与 React 前端项目结构。
- 实现 PostgreSQL 迁移、会话认证、API Key 认证与登录限流。
- 首次启动在日志输出初始化 Token, 由前端凭 Token 创建管理员账号, 不再通过环境变量创建。
- 实现多用户管理、角色控制和按域名/子域名分配解析权限。
- 实现 DNS 平台账号管理, 支持 Cloudflare、阿里云 DNS、阿里云 ESA、DNSPod、腾讯云 EdgeOne、华为云 DNS、百度云 DNS、火山引擎 DNS、京东云 DNS、青云 DNS、西部数码、宝塔域名、DNSLA、Spaceship、NameSilo、HE.net、AWS Route 53、PowerDNS、Technitium、dynv6、彩虹聚合 DNS、GoEdge 共 22 个平台。
- 每个平台驱动提供独立单元测试, 覆盖认证签名、列表解析与写入请求。
- 实现操作日志、仪表盘统计与系统设置。
- 系统设置改为顶部标签页, 新增客户端 IP 获取方式选择, 从当前请求携带的有效 IP 请求头中读取。
- 修复设置标签页鼠标点击后焦点环残留到点击其他区域的问题。
- 侧边栏外观切换改为跟随系统、暗色、亮色三段式控件。
- 前端实现侧边栏布局、深色模式、响应式抽屉和全部核心管理页面。
- 提供 `docker-compose.yml`、`docker-compose-dev.yml` 与 GHCR 发布工作流。
