# IRR PrefixPilot — 生产环境部署与运维运行指南

[![CI Build](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Platform](https://img.shields.io/badge/OS-Debian%2013%2B%20%7C%20Ubuntu%2024.04%2B-A81D33?logo=debian)
![Database](https://img.shields.io/badge/DB-PostgreSQL%20%7C%20MySQL%20%7C%20MariaDB-336791)
[![License: AGPL-3.0-only](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](./LICENSE)

[English](./README.md) | **简体中文**

**IRR PrefixPilot**（`irr-prefixpilot`）是面向多线 IDC 与 ISP 运营商现网设计的 **BGP Peer 开局配置归档与 IRR Prefix-List 自动化同步平台**，全面支持 **Juniper Junos OS**（Global、`routing-instances` 与 `logical-systems` 多层级架构）。

编译好的**后端服务端程序**（`irr-prefixpilot-linux-amd64` / `arm64`）与**前端 UI 静态文件包**（`irr-prefixpilot-web-dist.tar.gz`）均已自动发布在 [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases) 页面，生产服务器直接下载部署即可，无需任何编译环境。

---

## 目录

1. [核心功能概览](#1-核心功能概览)
2. [服务器配置与防火墙网络要求](#2-服务器配置与防火墙网络要求)
3. [第一步：系统依赖与数据库部署安装](#3-第一步系统依赖与数据库部署安装)
4. [第二步：后端服务端程序部署安装 (`irr-prefixpilot`)](#4-第二步后端服务端程序部署安装-irr-prefixpilot)
5. [第三步：前端 Web UI 部署安装（Caddy / Nginx / Apache）](#5-第三步前端-web-ui-部署安装caddy--nginx--apache)
6. [第四步：Juniper 路由器侧受限账号配置](#6-第四步juniper-路由器侧受限账号配置)
7. [第五步：首次登录初始化与现网平滑上线流程](#7-第五步首次登录初始化与现网平滑上线流程)
8. [日常运维、日志轮转与平滑升级](#8-日常运维日志轮转与平滑升级)

---

## 1. 核心功能概览

* **纯 IRR 驱动（`bgpq4` 全场景 IPv4 + IPv6 双栈，原生支持自建或公网 IRRd）**：默认连接 `rr.ntt.net:43`，支持在 Web 端随时指定**自建或特定 IRRd 服务器地址（`bgpq4 -h host[:port]`，全局配置、一键连通探测及单策略覆盖）**，支持在 Web 端自由调整 **IPv4 / IPv6 `-m` 最大掩码长度（全局默认 `/24` 与 `/48`，支持单策略覆盖如 `/32`、`/64` 并自动联动入向策略）**；全面覆盖**单 ASN 包含 `v4+v6`**、**独立 `IPv6 ASN`** 以及**单客户绑定多个 ASN**，内置**空列表拦截**、**策略级最大条数熔断（默认 `100,000`，填 `0` 为无上限）**、**单次暴跌保护（`drop_guard_pct`）**三重防呆。
* **单客户多 ASN 与共享 / 独立 IRR 策略池（Multi-ASN & Policy Pool）**：支持同一客户名下绑定多个 ASN 并配置一套或多套 IRR 策略——完美支持**多 ASN 共用同一个 `AS-SET`**（可选开启 **Shared Router Prefix-List** 生成共享 `PL-C-<SCOPE>-<CUST>-<POLICY>`，在同一台路由器上仅维护一份 40K~50K 前缀表而不重复翻倍，同时每个 BGP Peer 仍独立拥有各自的 `peer-as`、`bgp group` 与 `RP-C-...` 策略）、**不同 ASN 使用不同 `AS-SET`** 以及**部分共用 + 部分独立的混合场景**。
* **全字典化点选与指定源 IP（Loopback IP）出向连接**：支持在 Web 端配置服务器连接路由器的**出向源 IP（如 Loopback IP，支持全局默认 + 单台 Router 独立指定）**，精准匹配路由器 `lo0` 防火墙白名单；同时支持在 Web 端自定义多台边界 Router、`logical-systems`、`routing-instances`、BGP Communities 与产品线预设（亦支持通过只读 NETCONF `Scan Dict` 一键扫描导入）。
* **四步 BGP Peer 开局向导与永久归档**：支持单栈（`IPv4` / `IPv6`）或**一键双栈（`Dual-Stack: IPv4 + IPv6`）**同时开通并生成两套绑定记录（`PL-C-...` 与 `PL-C-...-V6`）；下拉选择 Router / LSYS / VR 并勾选 Community，一键渲染加固后的标准 Junos `set` 开局配置（杜绝 `0.0.0.0/0` / `::/0` 临时裸奔、强制黑洞 `next-hop discard`、消除 `then next term` 穿透漏洞），配置永久保存在对应 Peer 档案中。
* **三种同步模式与双轨历史版本库**：每个 Peer 独立设置 `observe_only`（只生成不下发）、`manual_approve`（人工审批下发）、`auto_apply`（自动下发）；同时保留 `bgpq4` 历史版本与路由器实际 `prefix-list` 类 Oxidized 历史版本，集成 **Monaco 万行级虚拟滚动 Diff 对比器**（支持 **Light / Dark / Auto** 三种主题）与一键 NETCONF 回滚。
* **现网零冲击原子下发**：路由器内核级正则锁死仅允许修改 `PL-*` 前缀表 + NETCONF 独占锁（自动避让人工 CLI 未提交变更）+ `replace:` 局部更新 + 候选 Diff 范围断言 + `commit check` + 分批 `commit synchronize`。

---

## 2. 服务器配置与防火墙网络要求

### 推荐服务器配置（Debian 13 Trixie / Ubuntu 24.04 LTS 及以上）

| 现网规模 | CPU | 内存 (RAM) | 磁盘 (SSD) | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| **标准生产环境**<br>*(100 客户 / 200+ Peers / 单客 1K~10K 前缀)* | **2 ~ 4 vCPU** | **4 GB** | **40 GB** | 后端进程常驻内存仅约 80 MB；4 GB 主要供本机数据库缓存历史快照（若连接外部独立数据库，**2 GB** 即可） |
| **大型骨干环境**<br>*(500+ 客户 / 1000+ Peers)* | **4 vCPU** | **8 GB** | **80 GB** | 支撑更高并发 `bgpq4` 拉取与长期历史版本留存 |
| **超大规模 Transit 环境**<br>*(1,000~2,000 个 AS-SET / 单客 40K~50K+ 前缀)* | **8 vCPU** | **8 ~ 16 GB** | **160 GB+** | 流式落库架构确保 Go 进程内存峰值 < 150 MB；强烈建议配合**内网自建 IRRd v4 镜像**（`irr_private_worker_concurrency: 24~48`），全量轮询仅需约 2~3 分钟 |

### 网络与防火墙放行矩阵

| 流量方向 | 协议 / 端口 | 源 / 目标地址 | 用途说明 |
| :--- | :--- | :--- | :--- |
| **出向 (Outbound)** | **TCP `43`** *(或自建 IRRd 自定义端口)* + DNS `53` | 默认公网 IRRd（`rr.ntt.net:43`），或你在 Web 端配置的**内网自建 IRRd 服务器**（`bgpq4 -h`） | **`bgpq4` 必需**：查询客户 `AS-SET` / `ASN` 注册前缀 |
| **出向 (Outbound)** | **TCP `830`** | 机房各台 Juniper MX 边界路由器管理 IP | **NETCONF 必需**：采集现网 `prefix-list` 与原子推送配置 |
| **出向 (Outbound)** | **TCP `443`** *(可选)* | 飞书 / 钉钉 / Slack / Telegram Webhook 地址 | 可选：发送待审批工单与防呆拦截告警通知 |
| **入向 (Inbound)** | **TCP `80` / `443`** | 运维办公网 / 跳板机 / VPN | 访问 Web 界面（后端 `127.0.0.1:8080` 与数据库端口仅监听本机回环，不对外暴露） |

---

## 3. 第一步：系统依赖与数据库部署安装

### 3.1 安装 `bgpq4` 并校准系统时间与时区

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

## 4. 第二步：后端服务端程序部署安装 (`irr-prefixpilot`)

从 [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest) 直接下载编译好的服务端二进制文件、配置模板与 `systemd` 服务单元：

### 4.1 创建专用系统账号、目录并下载服务端程序

```bash
# 1. 创建无登录权限的专用低权限运行用户及配置/日志目录
sudo useradd --system --no-create-home --shell /usr/sbin/nologin prefixpilot
sudo mkdir -p /etc/irr-prefixpilot /var/log/irr-prefixpilot

# 2. 下载编译好的服务端静态二进制（ARM64 服务器请改为 irr-prefixpilot-linux-arm64）
curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-linux-amd64 -o irr-prefixpilot
sudo install -m 0755 irr-prefixpilot /usr/bin/irr-prefixpilot
rm -f irr-prefixpilot

# 3. 下载配置文件模板与 systemd 服务单元
sudo curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/config.example.yaml -o /etc/irr-prefixpilot/config.yaml
sudo curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot.service -o /etc/systemd/system/irr-prefixpilot.service
```

### 4.2 修改后端配置 `/etc/irr-prefixpilot/config.yaml`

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
     # 由 Caddy / Nginx / Apache 直接托管前端 UI 静态文件时，设为 false 仅暴露 /api/*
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

### 4.3 收紧目录权限并启动服务端守护进程

```bash
sudo chown -R root:prefixpilot /etc/irr-prefixpilot
sudo chmod 0750 /etc/irr-prefixpilot
sudo chmod 0640 /etc/irr-prefixpilot/config.yaml
sudo chown -R prefixpilot:prefixpilot /var/log/irr-prefixpilot
sudo chmod 0750 /var/log/irr-prefixpilot

sudo systemctl daemon-reload
sudo systemctl enable --now irr-prefixpilot
sudo systemctl status irr-prefixpilot

# 健康检查：返回 {"service":"irr-prefixpilot","status":"ok"} 即代表服务端与数据库均已正常就绪
curl -s http://127.0.0.1:8080/api/health
```

---

## 5. 第三步：前端 Web UI 部署安装（Caddy / Nginx / Apache）

### 5.1 下载并解压前端 UI 静态文件包

从 [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest) 下载 `irr-prefixpilot-web-dist.tar.gz` 并解压至 `/var/www/irr-prefixpilot`：

```bash
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-web-dist.tar.gz

sudo mkdir -p /var/www/irr-prefixpilot
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
rm -f irr-prefixpilot-web-dist.tar.gz
```

### 5.2 配置并启动 Web 服务器（任选 Caddy、Nginx 或 Apache）

以下三套配置均已包含 Vue SPA 路由回退（`/index.html`）、`Monaco DiffEditor` 所需的 `worker-src 'self' blob:` 安全头、真实客户端 IP 透传，以及适配万行前缀双主控提交的 `180s` `/api/` 超时：

#### 方案 A：使用 Caddy v2（支持自动 HTTPS）

```bash
sudo apt install -y caddy

sudo tee /etc/caddy/Caddyfile <<'EOF'
prefixpilot.example.com {
	encode zstd gzip

	header {
		X-Content-Type-Options "nosniff"
		X-Frame-Options "DENY"
		Referrer-Policy "strict-origin-when-cross-origin"
		Content-Security-Policy "default-src 'self'; script-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
		-Server
	}

	handle /api/* {
		reverse_proxy 127.0.0.1:8080 {
			transport http {
				read_timeout 180s
				write_timeout 180s
			}
		}
	}

	handle {
		root * /var/www/irr-prefixpilot
		@immutable path /assets/*
		header @immutable Cache-Control "public, max-age=31536000, immutable"
		try_files {path} /index.html
		file_server
	}
}
EOF

# 将 prefixpilot.example.com 替换为你的域名（纯内网 HTTP 访问可改为 :80），然后重载：
sudo systemctl enable --now caddy
sudo systemctl reload caddy
```

#### 方案 B：使用 Nginx

```bash
sudo apt install -y nginx

sudo tee /etc/nginx/sites-available/irr-prefixpilot.conf <<'EOF'
server {
    listen 80;
    listen [::]:80;
    server_name prefixpilot.example.com;
    server_tokens off;

    add_header Content-Security-Policy "default-src 'self'; script-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "DENY" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;

    gzip on;
    gzip_types text/plain text/css application/json application/javascript font/ttf image/svg+xml;
    gzip_min_length 1024;

    root /var/www/irr-prefixpilot;
    index index.html;

    location /assets/ {
        expires 365d;
        add_header Cache-Control "public, max-age=31536000, immutable";
        try_files $uri =404;
    }

    location /api/ {
        proxy_pass         http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header   Host              $host;
        proxy_set_header   X-Real-IP         $remote_addr;
        proxy_set_header   X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header   X-Forwarded-Proto $scheme;
        proxy_read_timeout 180s;
        proxy_send_timeout 180s;
        client_max_body_size 10m;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
EOF

sudo ln -sf /etc/nginx/sites-available/irr-prefixpilot.conf /etc/nginx/sites-enabled/irr-prefixpilot.conf
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl enable --now nginx && sudo systemctl reload nginx
```

#### 方案 C：使用 Apache 2.4+

```bash
sudo apt install -y apache2
sudo a2enmod proxy proxy_http headers rewrite deflate

sudo tee /etc/apache2/sites-available/irr-prefixpilot.conf <<'EOF'
<VirtualHost *:80>
    ServerName prefixpilot.example.com
    ServerSignature Off

    DocumentRoot /var/www/irr-prefixpilot

    Header always set Content-Security-Policy "default-src 'self'; script-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
    Header always set X-Content-Type-Options "nosniff"
    Header always set X-Frame-Options "DENY"
    Header always set Referrer-Policy "strict-origin-when-cross-origin"

    AddOutputFilterByType DEFLATE text/html text/plain text/css application/json application/javascript font/ttf image/svg+xml

    ProxyPreserveHost On
    RequestHeader set X-Forwarded-Proto "http"
    ProxyPass        /api/ http://127.0.0.1:8080/api/ timeout=180
    ProxyPassReverse /api/ http://127.0.0.1:8080/api/

    <Directory /var/www/irr-prefixpilot>
        Options -Indexes +FollowSymLinks
        AllowOverride None
        Require all granted
        FallbackResource /index.html
    </Directory>

    <LocationMatch "^/assets/">
        Header set Cache-Control "public, max-age=31536000, immutable"
    </LocationMatch>

    ErrorLog ${APACHE_LOG_DIR}/irr-prefixpilot-error.log
    CustomLog ${APACHE_LOG_DIR}/irr-prefixpilot-access.log combined
</VirtualHost>
EOF

sudo a2dissite 000-default.conf
sudo a2ensite irr-prefixpilot.conf
sudo apache2ctl configtest && sudo systemctl enable --now apache2 && sudo systemctl reload apache2
```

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

完成以上四步后，数据库、后端服务端与前端 Web UI 已全部打通。按以下顺序即可零风险纳管现网业务：

1. **登录 Web 后台并修改初始密码**
   - 浏览器访问部署好的域名或内网地址（右上角可随时切换 **Light / Dark / Auto** 显示模式）。
   - 使用初始管理员账号登录：
     - **用户名**：`admin`
     - **初始密码**：`Admin@2026`
   - 登录后**立即点击右上角钥匙图标修改管理员密码**；如需分配团队账号，可在 **System & Logs → RBAC Users** 中创建 `operator`（日常开局与审批）或 `viewer`（只读查看）账号。

2. **配置边界路由器与下属子字典（左侧导航栏：`Border Routers` 层级树）**
   - 左侧导航栏将 **Logical-Systems**、**Routing-Instances**、**BGP Communities** 与 **Product Profiles** 作为子菜单收纳于 **Border Routers** 之下，展开即可直接新增/管理自定义 `logical-systems`、`routing-instances`、BGP Community 及产品线预设模板。
   - 若边界路由器 `lo0` 防火墙限制必须由服务器的特定 IP（如 Loopback IP）发起连接，可在 **Border Routers** 工具栏填写保存全局 **Default Source IP**（或在单台 Router 中单独填写 **Outbound Source / Loopback IP** 覆盖）。
   - 进入 **Border Routers → New Border Router**，填写管理 IP、端口 `830`、账号及密码或 SSH 私钥；点击 **Test** 验证连通性，点击 **Scan Dict** 亦可从现网路由器一键扫描导入存量实例与 Community，点击 **Collect** 采集现网基准 `prefix-list`。

3. **独立建档下游客户（`Customers`）与下拉配置 IRR 策略（`IRR Policies & Prefix Lists`）**
   - 进入独立的 **Customers** 模块，点击 **New Customer** 录入客户基础档案（客户简称、客户全称、**主 / IPv4 ASN** 及可选的独立 **IPv6 ASN**）。后续所有涉及客户的模块均通过下拉菜单直接选择该客户。
   - 若使用内网自建 IRRd（或特定 IRRd 服务器），可在 **System & Logs → Hot Settings & Cron** 中填写 **IRRd Server (`bgpq4 -h`)**（如 `10.20.1.50:43`），点击 **Test IRRd** 一键验证连通与版本返回后保存（留空则默认查 `rr.ntt.net:43`）。
   - 进入 **IRR Policies & Prefix Lists**，点击 **Configure Customer IRR Policy**，通过下拉菜单选择目标客户，配置 **IPv4 / IPv6 AS-SET**、掩码长度 `-m` 与最大前缀上限后保存，点击 **Query v4+v6** 立即并发拉取生成 IPv4 与 IPv6 快照版本。

4. **生成展示 BGP Peer 模板与三阶段前缀表同步（`BGP Peer Templates`）**
   - 点击 **New BGP Peer Template**：选择客户（目标 Router 为可选项，未绑定路由器也可纯在网页端渲染生成模板） $\rightarrow$ 选择单栈或 **Dual-Stack（IPv4 + IPv6）** 及 `Logical-System` / `Routing-Instance` $\rightarrow$ 勾选 BGP Communities $\rightarrow$ 在第四步直接预览、一键复制或下载标准 Junos `set` 配置模板并归档（**创建与保存 BGP Peer 仅在网页端生成和归档配置模板，绝不会向路由器直接下发接口、策略或 BGP 会话配置**）。
   - **推荐现网三步平滑切换**：
     1. **第一阶段（纯观测 `observe_only`）**：存量客户首次录入统一设为 `observe_only`，在 **Diff & Approvals** 面板核对 `bgpq4` 结果与现网实际列表差异，全程零下发。
     2. **第二阶段（人工确认 `manual_approve`）**：核对无误后切为 `manual_approve`，每次前缀更新生成待确认工单，运维在 Monaco Diff 界面审核后点击 **Approve & Push** 原子下发。
     3. **第三阶段（自动驾驶 `auto_apply`）**：对 IRR 维护规范的客户开启 `auto_apply`，并在 **System & Logs → Hot Settings & Cron** 中按需设定定时同步周期（如每 2 小时 `0 */2 * * *`）与告警 Webhook。

---

## 8. 日常运维、日志轮转与平滑升级

### 日志与排障（`/var/log/irr-prefixpilot/`）
* **实时日志**：当天活跃日志写入 `peer-sync.log`（记录每个 Peer 的 `trace_id` 拉取、对比与下发全链路明细）与 `system.log`（记录服务状态与 API 访问审计），也可直接在 Web 端 **System & Logs → Rotating Logs** 检索。
* **按日切割与压缩清理**：每日零点自动重命名为 `*.log.YYYY-MM-DD`，后台流式压缩为 `*.log.YYYY-MM-DD.gz`，并按 Web 设置的 `log_retention_days` 自动清理过期历史日志。
* **服务状态查看**：`sudo systemctl status irr-prefixpilot` 或 `sudo journalctl -u irr-prefixpilot -f`。

### 平滑升级服务端与前端 UI

```bash
# 1. 替换后端服务端二进制并重启服务（原 /etc/irr-prefixpilot/config.yaml 保持不变）
curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-linux-amd64 -o irr-prefixpilot
sudo install -m 0755 irr-prefixpilot /usr/bin/irr-prefixpilot
rm -f irr-prefixpilot
sudo systemctl restart irr-prefixpilot

# 2. 更新前端 Web UI 静态目录
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-web-dist.tar.gz
sudo rm -rf /var/www/irr-prefixpilot/*
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
rm -f irr-prefixpilot-web-dist.tar.gz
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

本项目采用 [GNU Affero General Public License v3.0 only (`AGPL-3.0-only`)](./LICENSE) 开源许可协议（仅限 v3.0 版本）发布。

Copyright (c) 2026 [Alan](mailto:alan.xiao@cionsiu.com). All rights reserved.
