# IRR PrefixPilot — 生产环境部署与运维运行指南

[![CI Build and Package](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Platform](https://img.shields.io/badge/OS-Debian%2013%2B%20%7C%20Ubuntu%2024.04%2B-A81D33?logo=debian)
![Database](https://img.shields.io/badge/DB-PostgreSQL%20%7C%20MySQL%20%7C%20MariaDB-336791)
![License](https://img.shields.io/badge/License-MIT-green)

[English](./README.md) | **简体中文**

**IRR PrefixPilot**（`irr-prefixpilot`）是面向多线 IDC 与 ISP 运营商现网设计的 **BGP Peer 开局配置归档与 IRR Prefix-List 自动化同步平台**，全面支持 **Juniper Junos OS**（Global、`routing-instances` 与 `logical-systems` 多层级架构）。

所有预编译后端二进制、Debian `.deb` 安装包与前端静态资源包均已由云端自动构建发布至 [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases)，线上部署**无需安装编译工具链，开箱即用**。

---

## 目录

1. [核心功能概览](#1-核心功能概览)
2. [服务器配置与防火墙网络要求](#2-服务器配置与防火墙网络要求)
3. [第一步：基础环境准备与数据库部署安装](#3-第一步基础环境准备与数据库部署安装)
4. [第二步：后端服务端部署安装 (`irr-prefixpilot`)](#4-第二步后端服务端部署安装-irr-prefixpilot)
5. [第三步：前端 Web UI 部署安装（Caddy / Nginx / Apache）](#5-第三步前端-web-ui-部署安装caddy--nginx--apache)
6. [第四步：Juniper 路由器侧受限账号配置](#6-第四步juniper-路由器侧受限账号配置)
7. [第五步：首次登录初始化与现网平滑上线流程](#7-第五步首次登录初始化与现网平滑上线流程)
8. [日常运维、日志轮转与版本升级](#8-日常运维日志轮转与版本升级)

---

## 1. 核心功能概览

* **纯 IRR 驱动（`bgpq4`）**：录入客户 `ASN` 与可选 `AS-SET`（未填 `AS-SET` 自动降级查 `AS<ASN>`），支持 `-A` 连续子网聚合与手工静态补充网段；内置**空列表拦截**、**客户级最大条数熔断（支持 1K~15K+）**、**单次暴跌保护（`drop_guard_pct`）**三重防呆。
* **全字典化点选配置**：支持在 Web 端自定义多台边界 Router、`logical-systems`、`routing-instances`、BGP Communities 与产品线预设（亦支持通过只读 NETCONF `Scan Dict` 从现网路由器一键扫描导入）。
* **四步 BGP Peer 开局向导与永久归档**：下拉选择 Router / LSYS / VR 并勾选 Community，一键渲染加固后的标准 Junos `set` 开局配置（杜绝 `0.0.0.0/0` 临时裸奔、强制黑洞 `next-hop discard`、消除 `then next term` 穿透漏洞），配置永久保存在对应 Peer 档案中。
* **三种同步模式与双轨历史版本库**：每个 Peer 独立设置 `observe_only`（只生成不下发）、`manual_approve`（人工审批下发）、`auto_apply`（自动下发）；同时保留 `bgpq4` 历史版本与路由器实际 `prefix-list` 类 Oxidized 历史版本，集成 **Monaco 万行级虚拟滚动 Diff 对比器**（支持 **Light / Dark / Auto** 三种主题）与一键 NETCONF 回滚。
* **现网零冲击原子下发**：路由器内核级正则锁死仅允许修改 `PL-*` 前缀表 + NETCONF 独占锁（自动避让人工 CLI 未提交变更）+ `replace:` 局部更新 + 候选 Diff 范围断言 + `commit check` + 分批 `commit synchronize`。

---

## 2. 服务器配置与防火墙网络要求

### 推荐服务器配置（Debian 13 Trixie / Ubuntu 24.04 LTS 及以上）

| 现网规模 | CPU | 内存 (RAM) | 磁盘 (SSD) | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| **标准生产环境**<br>*(100 客户 / 200+ Peers / 单客 1K~10K 前缀)* | **2 ~ 4 vCPU** | **4 GB** | **40 GB** | 后端进程常驻内存仅约 80 MB；4 GB 主要供本机数据库缓存历史快照（若连接外部独立数据库，**2 GB** 即可） |
| **大型骨干环境**<br>*(500+ 客户 / 1000+ Peers)* | **4 vCPU** | **8 GB** | **80 GB** | 支撑更高并发 `bgpq4` 拉取与长期历史版本留存 |

### 网络与防火墙放行矩阵

| 流量方向 | 协议 / 端口 | 源 / 目标地址 | 用途说明 |
| :--- | :--- | :--- | :--- |
| **出向 (Outbound)** | **TCP `43`** + DNS `53` | 公网 IRR 服务器（`whois.radb.net`、`whois.apnic.net`、`whois.ripe.net`、`whois.arin.net` 等） | **`bgpq4` 必需**：查询客户 `AS-SET` / `ASN` 注册前缀 |
| **出向 (Outbound)** | **TCP `830`** | 机房各台 Juniper MX 边界路由器管理 IP | **NETCONF 必需**：采集现网 `prefix-list` 与原子推送配置 |
| **出向 (Outbound)** | **TCP `443`** *(可选)* | 飞书 / 钉钉 / Slack / Telegram Webhook 地址 | 可选：发送待审批工单与防呆拦截告警通知 |
| **入向 (Inbound)** | **TCP `80` / `443`** | 运维办公网 / 跳板机 / VPN | 访问 Web 界面（后端 `127.0.0.1:8080` 与数据库端口仅监听本机回环，不对外暴露） |

---

## 3. 第一步：基础环境准备与数据库部署安装

### 3.1 安装系统基础组件并同步时区

确保系统时间与时区准确，以便定时 Cron 任务与每日 `00:00:00` 日志切割（`.log` $\rightarrow$ `.log.YYYY-MM-DD.gz`）精准执行：

```bash
sudo apt update
sudo apt install -y bgpq4 ca-certificates curl tar openssl tzdata systemd-timesyncd
sudo timedatectl set-timezone Asia/Hong_Kong
sudo timedatectl set-ntp true

# 验证 bgpq4 是否正常可用
bgpq4 -v
```

### 3.2 部署并初始化数据库（任选其一）

后端首次启动时会自动完成全量数据表建表迁移与初始管理员创建，只需提前建好空库与数据库账号即可（支持 **PostgreSQL 15+**、**MariaDB 10.6+** 或 **MySQL 8.0+**）：

#### 方案 A：部署 PostgreSQL（推荐，Debian 13 官方源自带 PostgreSQL 17）

```bash
sudo apt install -y postgresql
sudo systemctl enable --now postgresql

sudo -u postgres psql <<'EOF'
CREATE USER ipp WITH PASSWORD '请替换为高强度数据库密码!';
CREATE DATABASE irr_prefixpilot OWNER ipp ENCODING 'UTF8';
EOF
```

#### 方案 B：部署 MariaDB / MySQL

```bash
sudo apt install -y mariadb-server
sudo systemctl enable --now mariadb

sudo mariadb <<'EOF'
CREATE DATABASE IF NOT EXISTS irr_prefixpilot CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'ipp'@'127.0.0.1' IDENTIFIED BY '请替换为高强度数据库密码!';
GRANT ALL PRIVILEGES ON irr_prefixpilot.* TO 'ipp'@'127.0.0.1';
FLUSH PRIVILEGES;
EOF
```

---

## 4. 第二步：后端服务端部署安装 (`irr-prefixpilot`)

前往 [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest) 下载最新版本的安装包：

### 方式 A：通过 `.deb` 包一键安装（Debian 13+ / Ubuntu 24.04+ 强烈推荐）

`.deb` 包会自动检查依赖 `bgpq4`、自动创建低权限系统运行账号 `prefixpilot`、设置 `/etc/irr-prefixpilot` 与 `/var/log/irr-prefixpilot` 安全权限、释放 Web 服务器配置模板，并注册 `irr-prefixpilot.service` 服务：

```bash
# 1. 下载最新 .deb 安装包（请将 v1.1.2 替换为实际最新版本号）
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/irr-prefixpilot_1.1.2_amd64.deb

# 2. 使用 APT 安装
sudo apt install -y ./irr-prefixpilot_1.1.2_amd64.deb
```

### 方式 B：使用独立静态二进制手动部署（适用于任意 Linux x86_64 / ARM64 发行版）

若不使用 `.deb` 包，可直接下载单静态二进制部署：

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin prefixpilot
sudo mkdir -p /etc/irr-prefixpilot /var/log/irr-prefixpilot

curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/irr-prefixpilot-linux-amd64 -o irr-prefixpilot
sudo install -m 0755 irr-prefixpilot /usr/bin/irr-prefixpilot

curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/config.example.yaml -o config.yaml
sudo mv config.yaml /etc/irr-prefixpilot/config.yaml

sudo chown -R root:prefixpilot /etc/irr-prefixpilot && sudo chmod 0750 /etc/irr-prefixpilot
sudo chmod 0640 /etc/irr-prefixpilot/config.yaml
sudo chown -R prefixpilot:prefixpilot /var/log/irr-prefixpilot && sudo chmod 0750 /var/log/irr-prefixpilot
```
*(随后将仓库中的 `deploy/irr-prefixpilot.service` 放入 `/etc/systemd/system/irr-prefixpilot.service` 并执行 `sudo systemctl daemon-reload`。)*

### 修改后端配置 `/etc/irr-prefixpilot/config.yaml` 并启动服务

1. 生成两把独立的 32 字节高强度随机密钥：
   ```bash
   openssl rand -hex 32   # 第一把填入 security.master_key（用于加密数据库内路由器 SSH 私钥，请妥善备份！）
   openssl rand -hex 32   # 第二把填入 security.jwt_secret（用于签发登录 Token）
   ```

2. 编辑 `/etc/irr-prefixpilot/config.yaml`：
   ```yaml
   server:
     # 配合本机 Caddy / Nginx / Apache 部署时，仅监听本地回环地址即可
     listen: "127.0.0.1:8080"
     read_timeout_sec: 30
     write_timeout_sec: 180
     trusted_proxies:
       - "127.0.0.1"
       - "::1"
     # 若由外部 Caddy / Nginx / Apache 直接托管前端静态目录，可设为 false 仅暴露 /api/*
     serve_embedded_web: false

   database:
     # 可选值: postgres | mysql | mariadb
     driver: "postgres"
     # PostgreSQL 连接串示例:
     dsn: "host=127.0.0.1 port=5432 user=ipp password=请替换为高强度数据库密码! dbname=irr_prefixpilot sslmode=disable TimeZone=Asia/Hong_Kong"
     # MariaDB / MySQL 连接串示例:
     # dsn: "ipp:请替换为高强度数据库密码!@tcp(127.0.0.1:3306)/irr_prefixpilot?charset=utf8mb4&parseTime=True&loc=Asia%2FHong_Kong"
     max_open_conns: 25
     max_idle_conns: 10

   security:
     master_key: "<粘贴第一串64位十六进制密钥>"
     jwt_secret: "<粘贴第二串64位十六进制密钥>"
     jwt_expire_hours: 24

   runtime:
     bgpq4_path: "/usr/bin/bgpq4"
     log_dir: "/var/log/irr-prefixpilot"
     also_stdout: true
   ```

3. 启动后端服务并验证存活接口：
   ```bash
   sudo systemctl enable --now irr-prefixpilot
   sudo systemctl status irr-prefixpilot

   # 健康检查：返回 {"service":"irr-prefixpilot","status":"ok"} 即代表后端与数据库已正常就绪
   curl -s http://127.0.0.1:8080/api/health
   ```

---

## 5. 第三步：前端 Web UI 部署安装（Caddy / Nginx / Apache）

### 5.1 下载并解压前端静态资源包

从 GitHub Release 下载 `irr-prefixpilot-web-dist.tar.gz` 并解压至 `/var/www/irr-prefixpilot`：

```bash
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/irr-prefixpilot-web-dist.tar.gz

sudo mkdir -p /var/www/irr-prefixpilot
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
```

> **提示**：安装 `.deb` 包后，三套主流 Web 服务器的生产配置模板已自动释放至 `/etc/irr-prefixpilot/webserver/` 目录（均已配好 Vue SPA 路由回退、`Monaco DiffEditor` 所需的 `worker-src 'self' blob:` 安全头、真实 IP 透传，以及适配万行前缀双主控提交的 `180s` `/api/` 超时）。

### 5.2 配置并启动 Web 服务器（三选一）

#### 方案 A：使用 Caddy v2（自动签发与续期 HTTPS）

```bash
sudo apt install -y caddy
sudo cp /etc/irr-prefixpilot/webserver/Caddyfile /etc/caddy/Caddyfile
# 编辑 Caddyfile，将 prefixpilot.example.com 替换为实际域名（纯内网 HTTP 可改为 :80）
sudo nano /etc/caddy/Caddyfile
sudo systemctl enable --now caddy
sudo systemctl reload caddy
```

#### 方案 B：使用 Nginx

```bash
sudo apt install -y nginx
sudo cp /etc/irr-prefixpilot/webserver/nginx.conf /etc/nginx/sites-available/irr-prefixpilot.conf
# 编辑 server_name 域名或内网 IP（后续可直接执行 certbot --nginx 挂载 HTTPS 证书）
sudo nano /etc/nginx/sites-available/irr-prefixpilot.conf
sudo ln -sf /etc/nginx/sites-available/irr-prefixpilot.conf /etc/nginx/sites-enabled/irr-prefixpilot.conf
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl enable --now nginx && sudo systemctl reload nginx
```

#### 方案 C：使用 Apache 2.4+

```bash
sudo apt install -y apache2
sudo a2enmod proxy proxy_http headers rewrite deflate
sudo cp /etc/irr-prefixpilot/webserver/apache.conf /etc/apache2/sites-available/irr-prefixpilot.conf
sudo nano /etc/apache2/sites-available/irr-prefixpilot.conf
sudo a2dissite 000-default.conf
sudo a2ensite irr-prefixpilot.conf
sudo apache2ctl configtest && sudo systemctl enable --now apache2 && sudo systemctl reload apache2
```

*(补充说明：如果不想单独解压维护 `/var/www/irr-prefixpilot` 静态目录，也可将 `config.yaml` 中的 `serve_embedded_web` 保持为 `true`，直接让 Caddy / Nginx / Apache 将全站 `/` 反向代理至 `http://127.0.0.1:8080` 即可，二进制已完整内嵌前端 UI。)*

---

## 6. 第四步：Juniper 路由器侧受限账号配置

1. 在 Linux 服务器上生成一把专用 `ed25519` SSH 密钥对：
   ```bash
   ssh-keygen -t ed25519 -C "irr-prefixpilot" -f ./irr_bot_ed25519 -N ""
   cat ./irr_bot_ed25519.pub
   ```

2. 登录机房各台 **Juniper MX / Junos OS** 边界路由器，开启 SSH NETCONF 并创建内核级最小权限账号 `irr-bot`（从 Junos 系统底层锁死仅允许修改 `PL-*` 前缀列表，绝无权限触碰接口、BGP 会话或策略语句）：
   ```junos
   set system services netconf ssh
   set system login class IRR-PREFIXPILOT-BOT permissions view
   set system login class IRR-PREFIXPILOT-BOT permissions view-configuration
   set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^policy-options prefix-list PL-.*"
   set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^logical-systems .* policy-options prefix-list PL-.*"

   set system login user irr-bot class IRR-PREFIXPILOT-BOT authentication ssh-ed25519 "ssh-ed25519 AAAA..."
   commit and-quit
   ```

---

## 7. 第五步：首次登录初始化与现网平滑上线流程

完成以上四步后，系统已具备完整线上运行条件。按以下顺序即可零风险纳管现网业务：

1. **登录 Web 后台并修改初始密码**
   - 浏览器访问部署好的域名或内网地址（右上角可随时切换 **Light / Dark / Auto** 显示模式）。
   - 使用初始管理员账号登录：
     - **用户名**：`admin`
     - **初始密码**：`Admin@2026`
   - 登录后**立即点击右上角钥匙图标修改管理员密码**；如需分配团队账号，可在 **System & Logs → RBAC Users** 中创建 `operator`（日常开局与审批）或 `viewer`（只读查看）账号。

2. **录入边界路由器并建立字典库（`Routers & Communities`）**
   - 进入 **Routers → Add Border Router**，填写路由器主机名、机房代号、管理 IP、端口 `830`、账号 `irr-bot`，并将 `./irr_bot_ed25519` 私钥全文粘贴保存（保存后私钥已加密入库，可在服务器执行 `shred -u ./irr_bot_ed25519*` 销毁本地私钥文件）。
   - 点击该路由器的 **Test** 按钮确认 SSH NETCONF 连通成功。
   - 点击 **Scan Dict** 一键从路由器自动扫描导入现存的 `Logical-Systems`、`Routing-Instances` 与 `BGP Communities`（也可在上方对应标签页纯手工新增定义各业务场景下的自定义实例名与产品线预设 `Product Profiles`）。
   - 点击 **Collect** 采集一次路由器上当前所有的实际 `prefix-list` 作为基准版本。

3. **录入下游客户并拉取 IRR（`Customers & IRR`）**
   - 点击 **Add Customer** 录入客户简称、客户 `ASN`、选填 `AS-SET` 及该客户的最大前缀条数上限（如普通客户 `500`、云客户 `15000`），点击 **Query bgpq4** 立即拉取生成首个 `bgpq4` 快照版本。

4. **配置 Peer 绑定与三阶段零风险割接（`Peers & Config Vault`）**
   - 点击 **New Customer Peer Wizard**：选择客户与目标 Router（双上联可一次勾选两台） $\rightarrow$ 从下拉框选择目标 `Logical-System` 与 `Routing-Instance` $\rightarrow$ 勾选需要附加的 BGP Communities $\rightarrow$ 预览并持久保存标准开局配置。
   - **推荐现网三步平滑切换**：
     1. **第一阶段（纯观测 `observe_only`）**：存量客户首次录入统一设为 `observe_only`，在 **Diff & Approvals** 面板核对 `bgpq4` 结果与现网实际列表差异，全程零下发。
     2. **第二阶段（人工确认 `manual_approve`）**：核对无误后切为 `manual_approve`，每次前缀更新生成待确认工单，运维在 Monaco Diff 界面审核后点击 **Approve & Push** 原子下发。
     3. **第三阶段（自动驾驶 `auto_apply`）**：对 IRR 维护规范的客户开启 `auto_apply`，并在 **System & Logs → Hot Settings & Cron** 中按需设定定时同步周期（如每 2 小时 `0 */2 * * *`）与告警 Webhook。

---

## 8. 日常运维、日志轮转与版本升级

### 日志与排障（`/var/log/irr-prefixpilot/`）
* **实时日志**：当天活跃日志写入 `peer-sync.log`（记录每个 Peer 的 `trace_id` 拉取、对比与下发全链路明细）与 `system.log`（记录服务状态与 API 访问审计），也可直接在 Web 端 **System & Logs → Rotating Logs** 检索。
* **按日切割与压缩清理**：每日零点自动重命名为 `*.log.YYYY-MM-DD`，后台流式压缩为 `*.log.YYYY-MM-DD.gz`，并按 Web 设置的 `log_retention_days` 自动清理过期历史日志。
* **服务状态查看**：`sudo systemctl status irr-prefixpilot` 或 `sudo journalctl -u irr-prefixpilot -f`。

### 平滑升级新版本

```bash
# 1. 升级后端 .deb 包（自动保留已有的 /etc/irr-prefixpilot/config.yaml 不会覆盖）
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/<新版本TAG>/irr-prefixpilot_<新版本号>_amd64.deb
sudo apt install -y ./irr-prefixpilot_<新版本号>_amd64.deb
sudo systemctl restart irr-prefixpilot

# 2. 更新前端静态资源目录（若采用外部 Web 服务器静态托管模式）
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/<新版本TAG>/irr-prefixpilot-web-dist.tar.gz
sudo rm -rf /var/www/irr-prefixpilot/*
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
```

### 环境变量覆盖清单（`IPP_` 前缀）

| 环境变量名 | 说明 |
| :--- | :--- |
| `IPP_SERVER_LISTEN` | HTTP 监听地址（如 `127.0.0.1:8080`） |
| `IPP_SERVER_TRUSTED_PROXIES` | 受信反向代理 IP/网段列表，逗号分隔（默认 `127.0.0.1,::1`） |
| `IPP_SERVER_SERVE_EMBEDDED_WEB` | 是否启用二进制内嵌前端托管（`true` / `false`） |
| `IPP_DATABASE_DRIVER` | 数据库驱动：`postgres`、`mysql`、`mariadb` 或 `sqlite` |
| `IPP_DATABASE_DSN` | 数据库连接字符串 |
| `IPP_SECURITY_MASTER_KEY` | 路由器凭据 AES-256-GCM 加密主密钥 |
| `IPP_SECURITY_JWT_SECRET` | 登录 JWT 签名密钥 |
| `IPP_RUNTIME_BGPQ4_PATH` | `bgpq4` 可执行文件路径（默认 `/usr/bin/bgpq4`） |
| `IPP_RUNTIME_LOG_DIR` | 日志存放目录（默认 `/var/log/irr-prefixpilot`） |

---

## 开源许可

MIT License — Copyright (c) 2026 Alan `<alan.xiao@cionsiu.com>`
