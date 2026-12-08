# IRR PrefixPilot — Production Deployment & Operations Guide

[![CI Build](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Platform](https://img.shields.io/badge/OS-Debian%2013%2B%20%7C%20Ubuntu%2024.04%2B-A81D33?logo=debian)
![Database](https://img.shields.io/badge/DB-PostgreSQL%20%7C%20MySQL%20%7C%20MariaDB-336791)
[![License: AGPL-3.0-only](https://img.shields.io/badge/License-AGPL--3.0--only-blue.svg)](./LICENSE)

**English** | [简体中文](./README_ZH.md)

**IRR PrefixPilot** (`irr-prefixpilot`) is a carrier-grade **BGP Peer Turn-Up & IRR Prefix-List Automation Platform** built for multi-homed IDC and ISP networks running **Juniper Junos OS** across Global, `routing-instances` (VR/VRF), and `logical-systems` (LSYS) contexts.

Pre-compiled **backend server binaries** (`irr-prefixpilot-linux-amd64` / `arm64`) and **frontend Web UI static bundles** (`irr-prefixpilot-web-dist.tar.gz`) are published on the [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases) page—no build toolchain is required on your production server.

---

## Table of Contents

1. [Core Capabilities](#1-core-capabilities)
2. [Server Sizing & Network Firewall Requirements](#2-server-sizing--network-firewall-requirements)
3. [Step 1: OS Dependencies & Database Deployment](#3-step-1-os-dependencies--database-deployment)
4. [Step 2: Backend Server Deployment (`irr-prefixpilot`)](#4-step-2-backend-server-deployment-irr-prefixpilot)
5. [Step 3: Frontend Web UI Deployment (Caddy / Nginx / Apache)](#5-step-3-frontend-web-ui-deployment-caddy--nginx--apache)
6. [Step 4: Juniper Junos Router Account Configuration](#6-step-4-juniper-junos-router-account-configuration)
7. [Step 5: Initial Sign-In & Smooth Production Cutover](#7-step-5-initial-sign-in--smooth-production-cutover)
8. [Operations, Log Rotation, & Upgrades](#8-operations-log-rotation--upgrades)

---

## 1. Core Capabilities

* **Pure IRR Driven (`bgpq4` Dual-Stack IPv4 + IPv6, Self-Hosted or Public IRRd)**: Connects by default to `rr.ntt.net:43` or to your **self-hosted / custom IRRd server (`bgpq4 -h host[:port]`)** configured in the Web UI (globally or per-policy, with 1-click TCP/`!v` probe); supports single ASN (`v4+v6`), dedicated `IPv6 ASN`, or **multiple ASNs under one Customer**, separate or shared `IPv4 AS-SET` / `IPv6 AS-SET` (including `SOURCE::AS-SET` root pinning and automatic fallback to `AS<ASN>`), Web-adjustable IPv4/IPv6 `-m` max mask lengths (default `/24` & `/48`, overridable globally or per-policy), `-A` subnet aggregation, static extra prefixes, and **empty-list**, **per-policy ceiling (`100K` default, `0` = unlimited)**, and **sudden drop-ratio (`drop_guard_pct`)** safety guardrails.
* **Multi-ASN Customers & Shared / Dedicated IRR Policy Pool**: Bind multiple ASNs to a single Customer entity and maintain one or more IRR Policies per Customer—supporting **multiple ASNs sharing one `AS-SET`** (with optional **Shared Router Prefix-List** `PL-C-<SCOPE>-<CUST>-<POLICY>` so 40K–50K prefixes are committed only once per router while each Peer keeps its own `peer-as`, `bgp group`, and `RP-C-...` policy), **different ASNs using separate `AS-SET`s**, or **hybrid combinations**.
* **Web-Defined Dictionaries & Loopback Source IP Binding**: Dynamically define Border Routers, custom `logical-systems`, custom `routing-instances`, BGP Communities, and IPT Product Profiles in the Web UI (or import them in 1 click via NETCONF `Scan Dict`), and bind outbound SSH NETCONF connections to a specific **Server Loopback / Source IP** (globally or per-router) to match router `lo0` firewall whitelists.
* **4-Step BGP Peer Turn-Up Wizard & Config Vault**: Single-stack (`inet` / `inet6`) or **1-click Dual-Stack (`IPv4 + IPv6`)** Peer provisioning across single or multi-homed routers; point-and-click assembly of hardened Junos `set` configurations (eliminating `0.0.0.0/0` / `::/0` placeholders, enforcing RTBH `next-hop discard`, fixing `then next term` policy fallthrough, and archiving each Peer's full BGP config permanently).
* **Three Sync Modes & Dual-Track Oxidized History**: Per-Peer `observe_only`, `manual_approve`, and `auto_apply` modes; independent rolling revision history (`N` versions) for both `bgpq4` snapshots and live router `prefix-list` states; virtualized 10K-line **Monaco DiffEditor** with **Light / Dark / Auto** themes and 1-click NETCONF rollback.
* **Zero-Impact Junos NETCONF Push**: Kernel-restricted login class + `<lock-configuration/>` exclusive lock + `replace:` stanza update + rollback diff scope assertion + `commit check` + batched `commit synchronize`.

---

## 2. Server Sizing & Network Firewall Requirements

### Recommended Server Specifications (Debian 13 Trixie / Ubuntu 24.04 LTS+)

| Deployment Scale | vCPU | Memory (RAM) | Disk (SSD) | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Standard Production**<br>*(100 Customers / 200+ Peers / 1K–10K prefixes)* | **2 – 4 vCPU** | **4 GB** | **40 GB** | Server binary uses ~80 MB RAM; 4 GB covers local PostgreSQL/MariaDB buffer cache (2 GB if using an external DB) |
| **Large Carrier Scale**<br>*(500+ Customers / 1000+ Peers)* | **4 vCPU** | **8 GB** | **80 GB** | Supports higher `bgpq4` concurrency and extended revision retention |
| **Hyperscale Transit**<br>*(1,000–2,000 AS-SETs / 40K–50K+ prefixes each)* | **8 vCPU** | **8 – 16 GB** | **160 GB+** | Streaming snapshot persistence keeps Go heap < 150 MB; pair with a **self-hosted IRRd v4** (`irr_private_worker_concurrency: 24–48`) for ~2–3 min full-table syncs |

### Firewall & Reachability Matrix

| Direction | Port / Protocol | Source / Destination | Purpose |
| :--- | :--- | :--- | :--- |
| **Outbound** | **TCP `43`** *(or custom IRRd port)* + DNS `53` | Default public IRRd (`rr.ntt.net:43`), or your self-hosted internal IRRd server (`bgpq4 -h` configured in Web UI) | **Required** for `bgpq4` prefix resolution |
| **Outbound** | **TCP `830`** | Management IPs of Juniper Junos border routers | **Required** for SSH NETCONF collection & atomic commits |
| **Outbound** | **TCP `443`** *(Optional)* | Slack / Lark / Telegram webhook endpoints | Optional ticket & safeguard alert notifications |
| **Inbound** | **TCP `80` / `443`** | Internal NOC / Bastion / VPN | Operator Web UI access via Caddy, Nginx, or Apache (`127.0.0.1:8080` and DB ports stay local-only) |

---

## 3. Step 1: OS Dependencies & Database Deployment

### 3.1 Install `bgpq4` & Configure System Time

Accurate time synchronization ensures reliable Cron execution and midnight log rotation (`.log` -> `.log.YYYY-MM-DD.gz`):

```bash
sudo apt update
sudo apt install -y bgpq4 ca-certificates curl tar openssl tzdata systemd-timesyncd
sudo timedatectl set-timezone Asia/Hong_Kong
sudo timedatectl set-ntp true

# Verify bgpq4 is operational
bgpq4 -v
```

### 3.2 Deploy and Initialize the Database (Choose One)

IRR PrefixPilot automatically creates and migrates all database tables on first startup. Choose **PostgreSQL 15+** (recommended), **MariaDB 10.6+**, or **MySQL 8.0+**:

#### Option A: PostgreSQL (Debian 13 ships PostgreSQL 17 natively)

```bash
sudo apt install -y postgresql
sudo systemctl enable --now postgresql

sudo -u postgres psql <<'EOF'
CREATE USER ipp WITH PASSWORD 'ReplaceWithStrongDBPassword!';
CREATE DATABASE irr_prefixpilot OWNER ipp ENCODING 'UTF8';
EOF
```

#### Option B: MariaDB / MySQL

```bash
sudo apt install -y mariadb-server
sudo systemctl enable --now mariadb

sudo mariadb <<'EOF'
CREATE DATABASE IF NOT EXISTS irr_prefixpilot CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'ipp'@'127.0.0.1' IDENTIFIED BY 'ReplaceWithStrongDBPassword!';
GRANT ALL PRIVILEGES ON irr_prefixpilot.* TO 'ipp'@'127.0.0.1';
FLUSH PRIVILEGES;
EOF
```

---

## 4. Step 2: Backend Server Deployment (`irr-prefixpilot`)

Download the pre-compiled server binary, configuration template, and `systemd` service unit from [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest):

### 4.1 Create System User, Directories, and Install Binary

```bash
# 1. Create dedicated unprivileged system user and directories
sudo useradd --system --no-create-home --shell /usr/sbin/nologin prefixpilot
sudo mkdir -p /etc/irr-prefixpilot /var/log/irr-prefixpilot

# 2. Download pre-compiled server binary (use irr-prefixpilot-linux-arm64 on ARM64 hosts)
curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-linux-amd64 -o irr-prefixpilot
sudo install -m 0755 irr-prefixpilot /usr/bin/irr-prefixpilot
rm -f irr-prefixpilot

# 3. Download bootstrap configuration file and systemd unit
sudo curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/config.example.yaml -o /etc/irr-prefixpilot/config.yaml
sudo curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot.service -o /etc/systemd/system/irr-prefixpilot.service
```

### 4.2 Configure `/etc/irr-prefixpilot/config.yaml`

1. Generate two independent 32-byte cryptographic secrets:
   ```bash
   openssl rand -hex 32   # Use for security.master_key (encrypts router SSH keys — back this up safely!)
   openssl rand -hex 32   # Use for security.jwt_secret
   ```

2. Edit `/etc/irr-prefixpilot/config.yaml`:
   ```yaml
   server:
     # Bind to 127.0.0.1:8080 when fronted by Caddy / Nginx / Apache on the same server
     listen: "127.0.0.1:8080"
     read_timeout_sec: 30
     write_timeout_sec: 180
     trusted_proxies:
       - "127.0.0.1"
       - "::1"
     # Set to false when Caddy / Nginx / Apache hosts static UI files from /var/www/irr-prefixpilot
     serve_embedded_web: false

   database:
     # Supported values: postgres | mysql | mariadb
     driver: "postgres"
     # PostgreSQL DSN:
     dsn: "host=127.0.0.1 port=5432 user=ipp password=ReplaceWithStrongDBPassword! dbname=irr_prefixpilot sslmode=disable TimeZone=Asia/Hong_Kong"
     # MariaDB / MySQL DSN alternative:
     # dsn: "ipp:ReplaceWithStrongDBPassword!@tcp(127.0.0.1:3306)/irr_prefixpilot?charset=utf8mb4&parseTime=True&loc=Asia%2FHong_Kong"
     max_open_conns: 25
     max_idle_conns: 10

   security:
     master_key: "<PASTE_FIRST_64_HEX_CHARS_HERE>"
     jwt_secret: "<PASTE_SECOND_64_HEX_CHARS_HERE>"
     jwt_expire_hours: 24

   runtime:
     bgpq4_path: "/usr/bin/bgpq4"
     log_dir: "/var/log/irr-prefixpilot"
     also_stdout: true
   ```

### 4.3 Lock Permissions & Start the Backend Service

```bash
sudo chown -R root:prefixpilot /etc/irr-prefixpilot
sudo chmod 0750 /etc/irr-prefixpilot
sudo chmod 0640 /etc/irr-prefixpilot/config.yaml
sudo chown -R prefixpilot:prefixpilot /var/log/irr-prefixpilot
sudo chmod 0750 /var/log/irr-prefixpilot

sudo systemctl daemon-reload
sudo systemctl enable --now irr-prefixpilot
sudo systemctl status irr-prefixpilot

# Verify API & database readiness (returns {"service":"irr-prefixpilot","status":"ok"})
curl -s http://127.0.0.1:8080/api/health
```

---

## 5. Step 3: Frontend Web UI Deployment (Caddy / Nginx / Apache)

### 5.1 Download and Extract the Frontend UI Bundle

Download `irr-prefixpilot-web-dist.tar.gz` from [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest) and extract it into `/var/www/irr-prefixpilot`:

```bash
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-web-dist.tar.gz

sudo mkdir -p /var/www/irr-prefixpilot
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
rm -f irr-prefixpilot-web-dist.tar.gz
```

### 5.2 Configure Your Web Server (Choose Caddy, Nginx, or Apache)

All three configurations below include HTML5 SPA fallback (`/index.html`), `worker-src 'self' blob:` CSP for Monaco DiffEditor WebWorkers, real client IP forwarding, and a `180s` `/api/` timeout for synchronous Junos `commit synchronize` operations:

#### Option A: Caddy v2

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

# Replace prefixpilot.example.com with your domain (or :80 for internal HTTP), then reload:
sudo systemctl enable --now caddy
sudo systemctl reload caddy
```

#### Option B: Nginx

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

#### Option C: Apache 2.4+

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

## 6. Step 4: Juniper Junos Router Account Configuration

1. On your Linux host, generate a dedicated `ed25519` SSH keypair for router automation:
   ```bash
   ssh-keygen -t ed25519 -C "irr-prefixpilot" -f ./irr_bot_ed25519 -N ""
   cat ./irr_bot_ed25519.pub
   ```

2. On each target **Juniper MX / Junos OS** router, create a kernel-enforced least-privilege login class that **only** permits modifying `PL-*` prefix-lists (protecting interfaces, BGP neighbors, and route policies at the OS level):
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

## 7. Step 5: Initial Sign-In & Smooth Production Cutover

1. **Sign In & Secure Admin Credentials**
   - Open your deployed URL in the browser (select **Light**, **Dark**, or **Auto** theme in the top-right corner).
   - Sign in with default credentials:
     - **Username**: `admin`
     - **Password**: `Admin@2026`
   - Click the **Key icon** in the top navigation bar immediately to update the `admin` password, and optionally create `operator` / `viewer` accounts under **System & Logs → RBAC Users**.

2. **Register Routers, Set Loopback Source IP & Populate Child Dictionaries (Left Sidebar: `Border Routers` Tree)**
   - In the left navigation bar under **Border Routers**, expandable child entries are nested for **Logical-Systems**, **Routing-Instances**, **BGP Communities**, and **Product Profiles**.
   - If your routers' `lo0` firewall filters only permit connections from a specific server Loopback or Management IP, set **Default Source IP** in the **Border Routers** toolbar (or override **Outbound Source / Loopback IP** per individual router).
   - Click **New Border Router**, enter the router management IP, port `830`, username `irr-bot`, and paste the SSH private key or password.
   - Click **Test** to verify SSH NETCONF connectivity (confirming the active Source IP).
   - Click **Scan Dict** to automatically import existing `logical-systems`, `routing-instances`, and `policy-options community` entries from the router—or define your custom entries directly under **Border Routers → Logical-Systems / Routing-Instances / BGP Communities / Product Profiles**.
   - Click **Collect** to snapshot all live `prefix-list` configurations currently on the router.

3. **Create Customers (`Customers`) & Configure IRR Policies (`IRR Policies & Prefix Lists`)**
   - In **Customers**, click **New Customer** to register the customer's master profile (**Customer Short Code**, **Organization Name**, **Primary / IPv4 ASN**, and optional dedicated **IPv6 ASN**). All other modules select customers directly from this master registry via dropdown menus.
   - If you run a self-hosted IRRd server (or prefer a specific IRRd endpoint), go to **System & Logs → Hot Settings & Cron**, enter **IRRd Server (`bgpq4 -h`)** (e.g. `10.20.1.50:43`), click **Test IRRd** to verify reachability, and save (leave blank to use default `rr.ntt.net:43`).
   - In **IRR Policies & Prefix Lists**, click **Configure Customer IRR Policy**, select the customer from the dropdown, configure **IPv4 AS-SET** / **IPv6 AS-SET**, optional IRRd / `-m` mask overrides, and `Max Prefixes` ceilings, then click **Query v4+v6** to populate both IPv4 and IPv6 IRR snapshots concurrently.

4. **Generate BGP Peer Templates & Execute Phased Prefix-List Cutover (`BGP Peer Templates`)**
   - Launch **New BGP Peer Template**: select customer (and optional target Router(s)), choose **IPv4 Only**, **IPv6 Only**, or **Dual-Stack (`IPv4 + IPv6`)**, pick `Logical-System` & `Routing-Instance` from the dropdowns, check desired inbound BGP Communities, and render/copy/download/archive the hardened Junos `set` template on the Web UI (**creating or saving a BGP Peer template never pushes BGP session, interface, or policy configs to routers**).
   - **Recommended 3-Stage Live Cutover**:
     1. **Stage 1 (`observe_only`)**: Keep existing peers in `observe_only` first; review live diffs in **Diff & Approvals** without pushing any changes to routers.
     2. **Stage 2 (`manual_approve`)**: Switch verified peers to `manual_approve`; approve change tickets in the **Monaco Diff Console** to push atomic NETCONF updates.
     3. **Stage 3 (`auto_apply`)**: Enable `auto_apply` for compliant customers and tune your Cron schedule & Webhook URL under **System & Logs → Hot Settings & Cron**.

---

## 8. Operations, Log Rotation, & Upgrades

### Log Files (`/var/log/irr-prefixpilot/`)
* Active daily logs write to `peer-sync.log` (per-Peer `trace_id` execution trail) and `system.log`.
* At `00:00:00` each day, logs atomically rotate to `peer-sync.log.YYYY-MM-DD` / `system.log.YYYY-MM-DD`, compress asynchronously into `.gz`, and prune files older than `log_retention_days` (configurable live in the Web UI).

### Upgrading Server Binary & Frontend UI

```bash
# 1. Replace backend server binary and restart daemon
curl -L https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-linux-amd64 -o irr-prefixpilot
sudo install -m 0755 irr-prefixpilot /usr/bin/irr-prefixpilot
rm -f irr-prefixpilot
sudo systemctl restart irr-prefixpilot

# 2. Refresh frontend Web UI static files
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest/download/irr-prefixpilot-web-dist.tar.gz
sudo rm -rf /var/www/irr-prefixpilot/*
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
rm -f irr-prefixpilot-web-dist.tar.gz
```

### Environment Variable Overrides (`IPP_*`)

| Variable | Description |
| :--- | :--- |
| `IPP_SERVER_LISTEN` | HTTP bind address (e.g. `127.0.0.1:8080`) |
| `IPP_SERVER_TRUSTED_PROXIES` | Comma-separated reverse-proxy IPs/CIDRs (`127.0.0.1,::1`) |
| `IPP_SERVER_SERVE_EMBEDDED_WEB` | `true` or `false` |
| `IPP_DATABASE_DRIVER` | `postgres`, `mysql`, `mariadb`, or `sqlite` |
| `IPP_DATABASE_DSN` | Database connection DSN string |
| `IPP_SECURITY_MASTER_KEY` | 32-byte secret key for AES-256-GCM credential encryption |
| `IPP_SECURITY_JWT_SECRET` | Secret key for signing HS256 JWT tokens |
| `IPP_RUNTIME_BGPQ4_PATH` | Path to `bgpq4` binary (default `/usr/bin/bgpq4`) |
| `IPP_RUNTIME_LOG_DIR` | Log directory (default `/var/log/irr-prefixpilot`) |

---

## License

Licensed under the [GNU Affero General Public License v3.0 only (`AGPL-3.0-only`)](./LICENSE).

Copyright (c) 2026 [Alan](mailto:alan.xiao@cionsiu.com). All rights reserved.
