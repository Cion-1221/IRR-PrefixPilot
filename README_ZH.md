# IRR PrefixPilot（BGP Peer 与 Prefix-List 自动化管理平台）

[![CI Build and Package](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs)
![License](https://img.shields.io/badge/License-MIT-green)

[English](./README.md) | **简体中文**

**IRR PrefixPilot**（`irr-prefixpilot`）是一套面向多线 IDC / ISP 运营商生产环境设计的**单静态二进制 BGP Peer 开局模板归档与 IRR Prefix-List 自动化同步平台**，原生深度适配 **Juniper Junos OS**（如 MX10003 边界路由器的 Global、`routing-instances` 与 `logical-systems` 多层级架构）。

---

## 核心特性

1. **纯 IRR 驱动（基于 `bgpq4`，免 RPKI 强依赖）**
   - 录入客户 `ASN` 与可选 `AS-SET`（填写 `AS-SET` 时查 `AS-SET`，留空时自动降级查询 `AS<ASN>`），支持叠加客户手工静态补充前缀（`extra_prefixes`）与 `-A` 连续网段聚合。
   - 内置有界并发协程池与严格参数数组隔离（`exec.CommandContext`，杜绝命令注入），常态化支撑单客户 **1K ~ 15K+ 条前缀**。
   - **三重防呆护栏**：空列表拦截（`empty_blocked`）、客户独立条数上限熔断（`exceed_limit_blocked`）、单次暴跌比例保护（`drop_guard_pct`，触发时自动拦截 `auto_apply` 转为待人工确认）。

2. **多路由器、Logical-Systems、Routing-Instances 与 BGP Community 全字典化管理**
   - 支持在 Web 端独立定义与维护多台边界路由器（`routers`）、自定义 **`logical-systems` 字典**（`/api/v1/logical-systems`）、自定义 **`routing-instances` 字典**（`/api/v1/routing-instances`，支持 `virtual-router` / `vrf` / `forwarding` 类型及父级 `logical-system` 嵌套归属）以及 **BGP Community 字典**（`ipt_advert` / `customer_tag` / `rtbh`），不内置硬编码特定业务名称，适配任意机房与多租户命名规范。
   - 支持**一键通过只读 NETCONF 从现网路由器扫描导入**已有的 `logical-systems`、全局与嵌套 `routing-instances` 及 `policy-options community` 自动充实字典库。
   - 在配置产品线预设模板、新建客户 BGP Peer 向导及筛选全量 Peer 列表时，全程通过下拉框/多选框联动点选 Router、`logical-system`、`routing-instance` 与 Community，告别手敲拼写错误。

3. **四步点选式 BGP Peer 开局向导与配置永久归档**
   - 自动识别 Global、`logical-systems`（LS）、`routing-instances`（VR）及 `LS + VR` 嵌套层级语法，支持双上联一次勾选多台 Router 批量开局。
   - **内置五大标准化安全加固**：开局直接写入真实 `bgpq4` 前缀（无记录时采用 RFC 5737 文档保留地址占位，彻底杜绝 `0.0.0.0/0` 裸奔）、强制 RTBH `then next-hop discard`、修复 `then next term` 策略穿透漏洞、统一启用 `remove-private` 与 `bmp monitor enable`、按前缀数自动推荐 `prefix-limit maximum`（含 `teardown 80 idle-timeout 30`）。
   - 每个 Peer 的完整 Junos `set` 开局配置永久保存在该 Peer 档案下，随时可查看、一键复制、下载或二次编辑重新渲染。

4. **三种同步模式自由切换与类 Oxidized 双轨历史版本库**
   - 每个 Peer 独立支持 **① 只生成不下发（`observe_only`）**、**② 人工确认下发（`manual_approve`）**、**③ 自动安全下发（`auto_apply`）**，并提供全局应急维护总开关。
   - 同时对 **`bgpq4` 生成列表** 与 **路由器实际生效 `prefix-list`** 保留独立历史版本（自动滚动裁剪保留最近 `N` 版），识别外部 CLI 手工漂移并支持**一键 NETCONF 回滚至任意历史版本**。
   - 前端内嵌 **`Monaco DiffEditor`** 虚拟滚动对比器（默认折叠未变更区域，万行级前缀表秒开），支持 **Light / Dark / Auto（跟随系统）** 三种主题模式自由切换。

5. **现网零冲击 Junos NETCONF 原子下发**
   - 采用路由器受限账号 + `<lock-configuration/>` 独占锁（若网工正在 CLI 编辑未提交则自动安全避让）+ `replace:` 局部替换 + 候选库 Diff 100% 范围安全断言 + `commit check` + 超大列表自动分批提交 + 双主控 `commit synchronize`，对在网 BGP 会话、存量有效流量与上游 IPT 零冲击。

6. **定制按日日志轮转与跨数据库统一兼容**
   - 独立输出逐 Peer 追踪日志 `peer-sync.log` 与系统日志 `system.log`；当日实时写入 `.log`，跨零点自动切割为 `.log.YYYY-MM-DD` 并支持后台异步压缩为 `.log.YYYY-MM-DD.gz` 及按保留天数自动清理。
   - 一套代码原生兼容 **PostgreSQL 15+**、**MySQL 8.0+** 与 **MariaDB 10.6+**（`LONGTEXT` 防截断 + 非空空字符串联合唯一键）。

---

## 目录结构

```text
irr-prefixpilot/
├── cmd/irr-prefixpilot/main.go     # 唯一静态二进制入口
├── pkg/
│   ├── logger/                     # .log -> .log.YYYY-MM-DD(.gz) 按日切割、异步压缩与检索模块
│   ├── iputil/                     # net/netip 校验、确定性数值排序与 Junos 配置块渲染
│   ├── diff/                       # Myers O(ND) + Patience 万行级 Unified Diff 对比模块
│   └── crypto/                     # AES-256-GCM 凭据加密、Bcrypt 密码哈希、JWT 签发校验
├── internal/
│   ├── config/                     # 极简 config.yaml 引导配置与 IPP_* 环境变量覆盖
│   ├── model/                      # 跨数据库 GORM 实体模型定义
│   ├── repository/                 # PostgreSQL / MySQL / MariaDB 持久化与历史版本滚动裁剪
│   ├── irr/                        # bgpq4 并发限流池与三重安全防呆引擎
│   ├── template/                   # Junos Global / LSYS / VR 标准化 BGP Peer 配置模板引擎
│   ├── routerdriver/               # 多厂商驱动抽象接口与 Junos SSH NETCONF 采集/原子下发实现
│   ├── scheduler/                  # robfig/cron 热更新定时调度器与未来 5 次执行预览
│   ├── service/                    # 四步自动化同步流水线与业务编排层
│   └── api/                        # Gin RESTful /api/v1 接口、RBAC 鉴权、审计日志与静态资源托管
├── web/                            # Vue 3 + Vite + TypeScript + Monaco DiffEditor（全英文界面 + 三态主题）
└── deploy/                         # config.example.yaml、systemd 安全加固服务单元、nfpm 打包配置
```

---

## 编译与部署指南（Debian 13+ / Ubuntu 24.04+）

### 1. 从源码编译前后端一体化单二进制

```bash
# 1. 构建前端静态资源至 web/dist
cd web
npm install
npm run build
cd ..

# 2. 运行后端单元测试与端到端集成测试
go test ./...

# 3. 纯静态编译 Linux amd64 二进制（已通过 //go:embed 内嵌前端产物）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/irr-prefixpilot ./cmd/irr-prefixpilot
```

### 2. 构建 `.deb` 安装包并部署

```bash
nfpm pkg -f deploy/nfpm.yaml -p deb -t dist/
sudo apt update
sudo apt install -y ./dist/irr-prefixpilot_1.1.0_amd64.deb
```

安装完成后编辑 `/etc/irr-prefixpilot/config.yaml`（配置数据库连接串 `dsn`、32 字节加密主密钥 `master_key` 及 `jwt_secret`），启动服务：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now irr-prefixpilot
```

### 默认初始管理员账号
- **用户名**：`admin`
- **初始密码**：`Admin@2026`（首次登录后请点击右上角钥匙图标修改密码）

---

## Web 服务器接入指南（Caddy / Nginx / Apache）

系统同时支持 **“外部 Web 服务器托管静态前端 + 反向代理 `/api/`”** 与 **“单二进制内嵌前端 + 纯反向代理”** 两种部署架构，生产级配置模板位于 `deploy/webserver/`（安装 `.deb` 包后亦自动释放至 `/etc/irr-prefixpilot/webserver/`）：

1. **方式 A：静态分离托管模式（推荐生产环境使用）**
   - 在 `/etc/irr-prefixpilot/config.yaml` 中将 `server.listen` 设为 `"127.0.0.1:8080"`（可选将 `serve_embedded_web` 设为 `false`）。
   - 将 Release 中的 `irr-prefixpilot-web-dist.tar.gz` 解压至 `/var/www/irr-prefixpilot`：
     ```bash
     sudo mkdir -p /var/www/irr-prefixpilot
     sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
     ```
   - 任选以下任一主流 Web 服务器加载对应配置（均已内置 SPA 路由回退、`Monaco DiffEditor` 所需的 `worker-src 'self' blob:` CSP 安全头、真实客户端 IP 透传以及适配万行前缀 `commit synchronize` 的 `180s` 代理超时）：
     - **Caddy v2**（`deploy/webserver/Caddyfile`）：
       ```bash
       sudo cp deploy/webserver/Caddyfile /etc/caddy/Caddyfile
       sudo systemctl reload caddy
       ```
     - **Nginx**（`deploy/webserver/nginx.conf`）：
       ```bash
       sudo cp deploy/webserver/nginx.conf /etc/nginx/sites-available/irr-prefixpilot.conf
       sudo ln -sf /etc/nginx/sites-available/irr-prefixpilot.conf /etc/nginx/sites-enabled/
       sudo nginx -t && sudo systemctl reload nginx
       ```
     - **Apache 2.4+**（`deploy/webserver/apache.conf`）：
       ```bash
       sudo a2enmod proxy proxy_http headers rewrite deflate
       sudo cp deploy/webserver/apache.conf /etc/apache2/sites-available/irr-prefixpilot.conf
       sudo a2ensite irr-prefixpilot.conf && sudo systemctl reload apache2
       ```

2. **方式 B：单二进制内嵌前端 + 纯反向代理模式**
   - 保持 `serve_embedded_web: true`，在 Caddy / Nginx / Apache 中直接将全站流量代理至 `http://127.0.0.1:8080`（三个模板文件内均附有单行反代配置注释）。
   - 若 Caddy / Nginx / Apache 与后端不在同一台主机，请将反代服务器内网 IP 加入 `config.yaml` 的 `server.trusted_proxies`（或环境变量 `IPP_SERVER_TRUSTED_PROXIES`），以确保审计日志准确记录真实访问者 IP。

---

## Juniper MX 路由器最小权限账号配置

在边界路由器上创建专用受限登录类，从 Junos 内核层面锁死仅允许修改 `PL-*` 前缀列表：

```junos
set system services netconf ssh
set system login class IRR-PREFIXPILOT-BOT permissions view
set system login class IRR-PREFIXPILOT-BOT permissions view-configuration
set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^policy-options prefix-list PL-.*"
set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^logical-systems .* policy-options prefix-list PL-.*"

set system login user irr-bot class IRR-PREFIXPILOT-BOT authentication ssh-ed25519 "ssh-ed25519 AAAA..."
```

---

## 环境变量覆盖说明（`IPP_` 前缀）

| 环境变量名 | 说明 |
| :--- | :--- |
| `IPP_SERVER_LISTEN` | HTTP 监听地址（默认 `0.0.0.0:8080`） |
| `IPP_DATABASE_DRIVER` | 数据库驱动：`postgres`、`mysql`、`mariadb` 或 `sqlite` |
| `IPP_DATABASE_DSN` | 数据库连接字符串 |
| `IPP_SECURITY_MASTER_KEY` | 用于加密路由器 SSH 私钥与 BGP MD5 的主密钥 |
| `IPP_SECURITY_JWT_SECRET` | JWT 签名密钥 |
| `IPP_RUNTIME_BGPQ4_PATH` | `bgpq4` 可执行文件路径（默认 `/usr/bin/bgpq4`） |
| `IPP_RUNTIME_LOG_DIR` | 本地按日轮转日志目录（默认 `/var/log/irr-prefixpilot`） |

---

## 开源许可

MIT License — Copyright (c) 2026 Alan `<alan.xiao@cionsiu.com>`
