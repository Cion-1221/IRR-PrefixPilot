# IRR PrefixPilot — Production Deployment & Operations Guide

[![CI Build and Package](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Platform](https://img.shields.io/badge/OS-Debian%2013%2B%20%7C%20Ubuntu%2024.04%2B-A81D33?logo=debian)
![Database](https://img.shields.io/badge/DB-PostgreSQL%20%7C%20MySQL%20%7C%20MariaDB-336791)
![License](https://img.shields.io/badge/License-MIT-green)

**English** | [简体中文](./README_ZH.md)

**IRR PrefixPilot** (`irr-prefixpilot`) is a carrier-grade **BGP Peer Turn-Up & IRR Prefix-List Automation Platform** designed for multi-homed IDC and ISP networks running **Juniper Junos OS** across Global, `routing-instances` (VR/VRF), and `logical-systems` (LSYS) contexts.

All pre-compiled binaries, Debian `.deb` installers, and standalone Web UI bundles are published ready-to-run on the [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases) page.

---

## Table of Contents

1. [Core Capabilities](#1-core-capabilities)
2. [Server Sizing & Network Firewall Requirements](#2-server-sizing--network-firewall-requirements)
3. [Step 1: OS Preparation & Database Deployment](#3-step-1-os-preparation--database-deployment)
4. [Step 2: Backend Server Deployment (`irr-prefixpilot`)](#4-step-2-backend-server-deployment-irr-prefixpilot)
5. [Step 3: Frontend Web UI Deployment (Caddy / Nginx / Apache)](#5-step-3-frontend-web-ui-deployment-caddy--nginx--apache)
6. [Step 4: Juniper Junos Router Account Configuration](#6-step-4-juniper-junos-router-account-configuration)
7. [Step 5: Initial Sign-In & Smooth Production Cutover](#7-step-5-initial-sign-in--smooth-production-cutover)
8. [Operations, Log Rotation, & Upgrades](#8-operations-log-rotation--upgrades)

---

## 1. Core Capabilities

* **Pure IRR Driven (`bgpq4`)**: Queries customer `AS-SET` (or automatically falls back to `AS<ASN>`), supports `-A` subnet aggregation and static extra prefixes, and enforces **empty-list**, **per-customer ceiling (`1K–15K+`)**, and **sudden drop-ratio (`drop_guard_pct`)** safety guardrails.
* **Web-Defined Dictionaries**: Dynamically define Border Routers, `logical-systems`, `routing-instances`, BGP Communities, and IPT Product Profiles in the Web UI (or import them in 1 click from live routers via read-only NETCONF `Scan Dict`).
* **4-Step BGP Peer Turn-Up Wizard & Config Vault**: Point-and-click assembly of hardened Junos `set` configurations (eliminating `0.0.0.0/0` placeholders, enforcing RTBH `next-hop discard`, fixing `then next term` policy fallthrough, and archiving each Peer's full BGP config permanently).
* **Three Sync Modes & Dual-Track Oxidized History**: Per-Peer `observe_only`, `manual_approve`, and `auto_apply` modes; independent rolling revision history (`N` versions) for both `bgpq4` snapshots and live router `prefix-list` states; virtualized 10K-line **Monaco DiffEditor** with **Light / Dark / Auto** themes and 1-click NETCONF rollback.
* **Zero-Impact Junos NETCONF Push**: Kernel-restricted login class + `<lock-configuration/>` exclusive lock + `replace:` stanza update + rollback diff scope assertion + `commit check` + batched `commit synchronize`.

---

## 2. Server Sizing & Network Firewall Requirements

### Recommended Server Specifications (Debian 13 Trixie / Ubuntu 24.04 LTS+)

| Deployment Scale | vCPU | Memory (RAM) | Disk (SSD) | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Standard Production**<br>*(100 Customers / 200+ Peers / 1K–10K prefixes)* | **2 – 4 vCPU** | **4 GB** | **40 GB** | Daemon uses ~80 MB RAM; 4 GB covers local PostgreSQL/MariaDB buffer cache (2 GB if using an external DB) |
| **Large Carrier Scale**<br>*(500+ Customers / 1000+ Peers)* | **4 vCPU** | **8 GB** | **80 GB** | Supports higher `bgpq4` concurrency and extended revision retention |

### Firewall & Reachability Matrix

| Direction | Port / Protocol | Source / Destination | Purpose |
| :--- | :--- | :--- | :--- |
| **Outbound** | **TCP `43`** + DNS `53` | Public IRR WHOIS servers (`whois.radb.net`, `whois.apnic.net`, `whois.ripe.net`, `whois.arin.net`, etc.) | **Required** for `bgpq4` prefix resolution |
| **Outbound** | **TCP `830`** | Management IPs of Juniper Junos border routers | **Required** for SSH NETCONF collection & atomic commits |
| **Outbound** | **TCP `443`** *(Optional)* | Slack / Lark / Telegram webhook endpoints | Optional ticket & safeguard alert notifications |
| **Inbound** | **TCP `80` / `443`** | Internal NOC / Bastion / VPN | Operator Web UI access via Caddy, Nginx, or Apache (`127.0.0.1:8080` and DB ports stay local-only) |

---

## 3. Step 1: OS Preparation & Database Deployment

### 3.1 Install Base Utilities & Configure Time Synchronization

Accurate system time ensures exact Cron execution and midnight log rollover (`.log` -> `.log.YYYY-MM-DD.gz`):

```bash
sudo apt update
sudo apt install -y bgpq4 ca-certificates curl tar openssl tzdata systemd-timesyncd
sudo timedatectl set-timezone Asia/Hong_Kong
sudo timedatectl set-ntp true

# Verify bgpq4 is operational
bgpq4 -v
```

### 3.2 Install and Initialize the Database (Choose One)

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

Download the latest release artifacts from [**GitHub Releases**](https://github.com/Cion-1221/IRR-PrefixPilot/releases/latest):

### Method A: Install via `.deb` Package (Recommended for Debian 13+ / Ubuntu 24.04+)

The `.deb` installer automatically verifies `bgpq4`, creates the unprivileged `prefixpilot` system user, sets directory permissions on `/etc/irr-prefixpilot` and `/var/log/irr-prefixpilot`, installs web server templates, and registers `irr-prefixpilot.service`:

```bash
# 1. Download the .deb package (replace v1.1.2 with the latest release version)
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/irr-prefixpilot_1.1.2_amd64.deb

# 2. Install via APT
sudo apt install -y ./irr-prefixpilot_1.1.2_amd64.deb
```

### Method B: Manual Binary Installation (Any Linux x86_64 / ARM64 Distribution)

If not using `.deb` packaging:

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
*(Copy `deploy/irr-prefixpilot.service` to `/etc/systemd/system/irr-prefixpilot.service` and run `sudo systemctl daemon-reload`.)*

### Configure `/etc/irr-prefixpilot/config.yaml` & Start the Backend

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
     # Set to false if Caddy / Nginx / Apache serves static files from /var/www/irr-prefixpilot
     serve_embedded_web: false

   database:
     # Set "postgres" or "mysql" (use "mysql" or "mariadb" for MariaDB / MySQL)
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

3. Start the backend daemon and verify health:
   ```bash
   sudo systemctl enable --now irr-prefixpilot
   sudo systemctl status irr-prefixpilot

   # Verify API & database readiness (returns {"service":"irr-prefixpilot","status":"ok"})
   curl -s http://127.0.0.1:8080/api/health
   ```

---

## 5. Step 3: Frontend Web UI Deployment (Caddy / Nginx / Apache)

### 5.1 Extract the Frontend Static Bundle

Download `irr-prefixpilot-web-dist.tar.gz` from the same GitHub Release and extract it into `/var/www/irr-prefixpilot`:

```bash
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/v1.1.2/irr-prefixpilot-web-dist.tar.gz

sudo mkdir -p /var/www/irr-prefixpilot
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
sudo chmod -R a+rX /var/www/irr-prefixpilot
```

> **Note**: Ready-to-use configuration templates are automatically installed under `/etc/irr-prefixpilot/webserver/` by the `.deb` package (and available in `deploy/webserver/` in the repository). All templates pre-configure SPA `index.html` routing, Monaco WebWorker CSP headers (`worker-src 'self' blob:`), real-IP forwarding, and `180s` `/api/` proxy timeouts.

### 5.2 Configure Your Web Server (Choose One)

#### Option A: Caddy v2 (Automatic HTTPS)

```bash
sudo apt install -y caddy
sudo cp /etc/irr-prefixpilot/webserver/Caddyfile /etc/caddy/Caddyfile
# Edit /etc/caddy/Caddyfile and replace prefixpilot.example.com with your domain or IP (:80)
sudo nano /etc/caddy/Caddyfile
sudo systemctl enable --now caddy
sudo systemctl reload caddy
```

#### Option B: Nginx

```bash
sudo apt install -y nginx
sudo cp /etc/irr-prefixpilot/webserver/nginx.conf /etc/nginx/sites-available/irr-prefixpilot.conf
# Edit server_name (and optionally enable TLS via certbot --nginx)
sudo nano /etc/nginx/sites-available/irr-prefixpilot.conf
sudo ln -sf /etc/nginx/sites-available/irr-prefixpilot.conf /etc/nginx/sites-enabled/irr-prefixpilot.conf
sudo rm -f /etc/nginx/sites-enabled/default
sudo nginx -t && sudo systemctl enable --now nginx && sudo systemctl reload nginx
```

#### Option C: Apache 2.4+

```bash
sudo apt install -y apache2
sudo a2enmod proxy proxy_http headers rewrite deflate
sudo cp /etc/irr-prefixpilot/webserver/apache.conf /etc/apache2/sites-available/irr-prefixpilot.conf
sudo nano /etc/apache2/sites-available/irr-prefixpilot.conf
sudo a2dissite 000-default.conf
sudo a2ensite irr-prefixpilot.conf
sudo apache2ctl configtest && sudo systemctl enable --now apache2 && sudo systemctl reload apache2
```

*(Alternative Single-Binary Mode: If you prefer not to manage `/var/www/irr-prefixpilot` separately, set `serve_embedded_web: true` in `config.yaml` and proxy `/` directly to `http://127.0.0.1:8080`.)*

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
   - Open `https://your-domain` in your browser (choose **Light**, **Dark**, or **Auto** theme in the top-right corner).
   - Sign in with default credentials:
     - **Username**: `admin`
     - **Password**: `Admin@2026`
   - Click the **Key icon** in the top navigation bar immediately to update the `admin` password, and optionally create `operator` / `viewer` accounts under **System & Logs → RBAC Users**.

2. **Register Routers & Populate Dictionaries (`Routers & Communities`)**
   - Go to **Routers & Communities → Routers → Add Border Router**, enter the router management IP, port `830`, username `irr-bot`, and paste the private key from `./irr_bot_ed25519` (encrypted in DB via AES-256-GCM; delete the local key file afterward: `shred -u ./irr_bot_ed25519*`).
   - Click **Test** to verify SSH NETCONF connectivity.
   - Click **Scan Dict** to automatically import existing `logical-systems`, `routing-instances`, and `policy-options community` entries from the router—or define your custom names manually under the **Logical-Systems**, **Routing-Instances**, **BGP Communities**, and **Product Profiles** tabs.
   - Click **Collect** to snapshot all live `prefix-list` configurations currently on the router.

3. **Onboard Customers (`Customers & IRR`)**
   - Add each downstream customer (`Customer Code`, `ASN`, optional `AS-SET`, and `Max Prefixes` ceiling), then click **Query bgpq4** to generate the initial `v1` IRR snapshot.

4. **Provision Peers & Execute Phased Cutover (`Peers & Config Vault`)**
   - Launch **New Customer Peer Wizard**: select target Router(s), pick `Logical-System` & `Routing-Instance` from the dropdowns, check desired inbound BGP Communities, preview/copy the hardened Junos turn-up `set` commands (for new peers), and save.
   - **Recommended 3-Stage Live Cutover**:
     1. **Stage 1 (`observe_only`)**: Keep existing peers in `observe_only` first; review live diffs in **Diff & Approvals** without pushing any changes to routers.
     2. **Stage 2 (`manual_approve`)**: Switch verified peers to `manual_approve`; approve change tickets in the **Monaco Diff Console** to push atomic NETCONF updates.
     3. **Stage 3 (`auto_apply`)**: Enable `auto_apply` for compliant customers and tune your Cron schedule & Webhook URL under **System & Logs → Hot Settings & Cron**.

---

## 8. Operations, Log Rotation, & Upgrades

### Log Files (`/var/log/irr-prefixpilot/`)
* Active daily logs write to `peer-sync.log` (per-Peer `trace_id` execution trail) and `system.log`.
* At `00:00:00` each day, logs atomically rotate to `peer-sync.log.YYYY-MM-DD` / `system.log.YYYY-MM-DD`, compress asynchronously into `.gz`, and prune files older than `log_retention_days` (configurable live in the Web UI).

### Zero-Downtime Version Upgrade

```bash
# 1. Upgrade backend .deb (preserves existing /etc/irr-prefixpilot/config.yaml)
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/<NEW_TAG>/irr-prefixpilot_<NEW_VER>_amd64.deb
sudo apt install -y ./irr-prefixpilot_<NEW_VER>_amd64.deb
sudo systemctl restart irr-prefixpilot

# 2. Refresh static Web UI bundle (if using Static Web Hosting mode)
curl -LO https://github.com/Cion-1221/IRR-PrefixPilot/releases/download/<NEW_TAG>/irr-prefixpilot-web-dist.tar.gz
sudo rm -rf /var/www/irr-prefixpilot/*
sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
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

MIT License — Copyright (c) 2026 Alan `<alan.xiao@cionsiu.com>`
