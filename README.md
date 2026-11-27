# IRR PrefixPilot

[![CI Build and Package](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/ci.yml)
[![Build and Release](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml/badge.svg)](https://github.com/Cion-1221/IRR-PrefixPilot/actions/workflows/release.yml)
![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go)
![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs)
![License](https://img.shields.io/badge/License-MIT-green)

**English** | [简体中文](./README_ZH.md)

**IRR PrefixPilot** (`irr-prefixpilot`) is a carrier-grade, single-binary **BGP Peer Turn-Up & IRR Prefix-List Automation Platform** purpose-built for multi-homed IDC and ISP networks running **Juniper Junos OS** (such as MX10003 border routers across Global, `routing-instances`, and `logical-systems` contexts).

---

## Key Capabilities

1. **Pure IRR Driven (`bgpq4`, Zero RPKI Hard Dependency)**
   - Register a customer's `ASN` and optional `AS-SET` (queries `AS-SET` when provided, or automatically falls back to `AS<ASN>`).
   - Bounded concurrent `bgpq4` worker pool with zero shell-injection risk (`exec.CommandContext` argument isolation), contiguous subnet aggregation (`-A`), and static extra-prefix merging.
   - **Triple Safety Guardrails**: Empty-result interception, per-customer prefix ceiling (`1K–15K+` scale ready), and sudden drop-ratio protection (`drop_guard_pct`) that automatically diverts suspicious drops from `auto_apply` into `manual_approve`.

2. **Dynamic Multi-Router, Logical-System, Routing-Instance, & BGP Community Dictionaries**
   - Define and manage multiple border routers (`site_code`, upstream `ipt_summary`), custom **`logical-systems`** (`/api/v1/logical-systems`), custom **`routing-instances`** (`/api/v1/routing-instances`, including `virtual-router` / `vrf` / `forwarding` and optional parent `logical-system` scoping), and **BGP Communities** (`ipt_advert`, `customer_tag`, `rtbh`) directly in the Web UI.
   - Includes 1-click **NETCONF Metadata Discovery (`Scan Dict`)** to scan existing `logical-systems`, `routing-instances` (both global and nested under `logical-systems`), and `policy-options community` definitions from live routers into the Web dictionaries.
   - Provisioning Product Profiles and BGP Peers uses pure dropdown/checkbox selection across Routers, Logical-Systems, Routing-Instances, and Communities—zero hardcoded environment names and zero manual typos.

3. **4-Step Hardened BGP Peer Turn-Up Wizard & Permanent Config Vault**
   - Supports Global, `logical-systems` (LS), `routing-instances` (VR), and nested `LS + VR` Junos hierarchies, plus multi-router batch turn-up for redundant dual-homing.
   - Eliminates `0.0.0.0/0` temporary whitelists, enforces `next-hop discard` on RTBH terms, eliminates `then next term` policy fallthrough vulnerabilities, enables `remove-private` + `bmp monitor enable`, and computes dynamic `prefix-limit maximum` (`teardown 80 idle-timeout 30`).
   - Permanently archives the complete Junos `set` configuration under each Peer for instant viewing, copying, downloading, or re-rendering.

4. **Three Per-Peer Synchronization Modes & Dual-Track Oxidized-Style History**
   - Independently configure each Peer as **`observe_only`**, **`manual_approve`**, or **`auto_apply`** (with a global emergency maintenance kill-switch).
   - Independent rolling version control (`N` revisions) and line-by-line diffing for **both** `bgpq4` generated snapshots and live router `prefix-list` states (including external CLI drift detection and 1-click NETCONF rollback).
   - Embedded **Monaco DiffEditor** with virtualized scrolling and unchanged-region folding for instant comparison of 10,000+ prefix lists, complete with **Light / Dark / Auto** theme switching.

5. **Zero-Impact Junos NETCONF Deployment**
   - Kernel-enforced least-privilege Junos login class (`allow-configuration-regexps` restricted strictly to `prefix-list PL-.*`), NETCONF `<lock-configuration/>` exclusive lock (gracefully yields if an engineer has uncommitted CLI changes), `replace:` atomic stanza loading, candidate rollback diff scope assertion, `<commit-configuration><check/></commit-configuration>`, batched chunking (`router_max_lines_per_commit`), and dual-RE `<synchronize/>` commit.

6. **Custom Daily Log Rotation & Cross-Database Portability**
   - Dedicated structured logs (`peer-sync.log` with per-peer `trace_id` and `system.log`) rotating cleanly at midnight into `.log.YYYY-MM-DD` and asynchronously compressing into `.log.YYYY-MM-DD.gz` with hot-configurable retention pruning.
   - Single GORM persistence layer compatible out-of-the-box with **PostgreSQL 15+**, **MySQL 8.0+**, and **MariaDB 10.6+** (`LONGTEXT` large-payload safety and `NOT NULL DEFAULT ''` composite unique keys).

---

## Project Architecture & Directory Layout

```text
irr-prefixpilot/
├── cmd/irr-prefixpilot/main.go     # Single static binary entrypoint
├── pkg/
│   ├── logger/                     # Daily .log -> .log.YYYY-MM-DD(.gz) rotating writer & query engine
│   ├── iputil/                     # net/netip CIDR normalization, deterministic sorting, Junos rendering
│   ├── diff/                       # Myers O(ND) + Patience 10K-scale Unified Diff engine
│   └── crypto/                     # AES-256-GCM credential cipher, Bcrypt hashing, HS256 JWT
├── internal/
│   ├── config/                     # Minimal config.yaml loader + IPP_* env overrides
│   ├── model/                      # Cross-DB GORM models (PostgreSQL / MySQL / MariaDB / SQLite)
│   ├── repository/                 # Data access layer, defaults seeding, rolling revision pruning
│   ├── irr/                        # Bounded bgpq4 worker pool & triple safety guardrails
│   ├── template/                   # Hardened Junos Global / LSYS / VR BGP turn-up template engine
│   ├── routerdriver/               # Multi-vendor Driver interface & Junos SSH NETCONF implementation
│   ├── scheduler/                  # Hot-reloadable robfig/cron/v3 scheduler & 5-run previewer
│   ├── service/                    # 4-stage sync pipeline & Peer/Router/Task business orchestration
│   └── api/                        # Gin RESTful /api/v1 handlers, RBAC, audit trail, embedded SPA
├── web/                            # Vue 3 + Vite + TypeScript + Monaco DiffEditor (Light/Dark/Auto)
└── deploy/                         # config.example.yaml, systemd hardened unit, nfpm .deb config
```

---

## Quick Start & Build Instructions

### Prerequisites
- **Go** 1.24+
- **Node.js** 20+ / 24+ and `npm`
- **`bgpq4`** installed on the target Linux host (`sudo apt install -y bgpq4` on Debian 13+ / Ubuntu 24.04+)
- **Database**: PostgreSQL 15+, MySQL 8.0+, or MariaDB 10.6+ (or `sqlite` for local evaluation)

### 1. Build Frontend & Single Static Binary

```bash
# 1. Build Vue 3 + Monaco Web UI into web/dist
cd web
npm install
npm run build
cd ..

# 2. Run Go unit & integration test suite
go test ./...

# 3. Compile zero-dependency static Linux amd64 binary (embeds web/dist)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/irr-prefixpilot ./cmd/irr-prefixpilot
```

### 2. Package & Deploy on Debian 13+ / Ubuntu 24.04+

If using [`nfpm`](https://nfpm.goreleaser.com/):

```bash
nfpm pkg -f deploy/nfpm.yaml -p deb -t dist/
sudo apt update
sudo apt install -y ./dist/irr-prefixpilot_1.1.0_amd64.deb
```

Edit `/etc/irr-prefixpilot/config.yaml` (set `database.driver`, `database.dsn`, `security.master_key`, and `security.jwt_secret`), then enable and start the service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now irr-prefixpilot
```

### Default Initial Login
- **Username**: `admin`
- **Password**: `Admin@2026` *(Change immediately after first login via the top-right key button in the Web UI.)*

---

## Web Server Deployment (Caddy / Nginx / Apache)

IRR PrefixPilot supports **two flexible web serving topologies** out of the box, with ready-to-use templates in `deploy/webserver/` (also installed to `/etc/irr-prefixpilot/webserver/` by the `.deb` package):

1. **Static Web Hosting + `/api/` Proxy (Recommended for High-Concurrency NOCs)**
   - Set `server.listen: "127.0.0.1:8080"` (and optionally `server.serve_embedded_web: false`) in `/etc/irr-prefixpilot/config.yaml`.
   - Extract `irr-prefixpilot-web-dist.tar.gz` into `/var/www/irr-prefixpilot`:
     ```bash
     sudo mkdir -p /var/www/irr-prefixpilot
     sudo tar -xzf irr-prefixpilot-web-dist.tar.gz -C /var/www/irr-prefixpilot
     ```
   - Configure your preferred web server using our hardened templates (pre-configured with HTML5 SPA fallback, `worker-src 'self' blob:` CSP for Monaco DiffEditor WebWorkers, `X-Forwarded-For` real-IP forwarding, and `180s` upstream timeouts for Junos `commit synchronize`):
     - **Caddy v2** (`deploy/webserver/Caddyfile`):
       ```bash
       sudo cp deploy/webserver/Caddyfile /etc/caddy/Caddyfile
       sudo systemctl reload caddy
       ```
     - **Nginx** (`deploy/webserver/nginx.conf`):
       ```bash
       sudo cp deploy/webserver/nginx.conf /etc/nginx/sites-available/irr-prefixpilot.conf
       sudo ln -sf /etc/nginx/sites-available/irr-prefixpilot.conf /etc/nginx/sites-enabled/
       sudo nginx -t && sudo systemctl reload nginx
       ```
     - **Apache 2.4+** (`deploy/webserver/apache.conf`):
       ```bash
       sudo a2enmod proxy proxy_http headers rewrite deflate
       sudo cp deploy/webserver/apache.conf /etc/apache2/sites-available/irr-prefixpilot.conf
       sudo a2ensite irr-prefixpilot.conf && sudo systemctl reload apache2
       ```

2. **Pure TLS Reverse Proxy to Embedded Single Binary**
   - Keep `server.serve_embedded_web: true` and `server.listen: "127.0.0.1:8080"` in `config.yaml`, and point Caddy / Nginx / Apache directly at `http://127.0.0.1:8080` (commented one-block alternative included in each config template).
   - If your reverse proxy runs on a separate machine, add its internal IP/CIDR to `server.trusted_proxies` (or `IPP_SERVER_TRUSTED_PROXIES`) so audit logs record accurate client IPs.

---

## Junos Router Least-Privilege Account Setup

Create a dedicated restricted login class on each Juniper MX router so the automation daemon can **only** modify `prefix-list PL-*` objects at the Junos kernel level:

```junos
set system services netconf ssh
set system login class IRR-PREFIXPILOT-BOT permissions view
set system login class IRR-PREFIXPILOT-BOT permissions view-configuration
set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^policy-options prefix-list PL-.*"
set system login class IRR-PREFIXPILOT-BOT allow-configuration-regexps "^logical-systems .* policy-options prefix-list PL-.*"

set system login user irr-bot class IRR-PREFIXPILOT-BOT authentication ssh-ed25519 "ssh-ed25519 AAAA..."
```

---

## Environment Variable Overrides (`IPP_*`)

| Variable | Description |
| :--- | :--- |
| `IPP_SERVER_LISTEN` | HTTP bind address (e.g. `0.0.0.0:8080`) |
| `IPP_DATABASE_DRIVER` | `postgres`, `mysql`, `mariadb`, or `sqlite` |
| `IPP_DATABASE_DSN` | Database connection DSN string |
| `IPP_SECURITY_MASTER_KEY` | 32-byte secret key for AES-256-GCM router credential encryption |
| `IPP_SECURITY_JWT_SECRET` | Secret key for signing HS256 JWT tokens |
| `IPP_RUNTIME_BGPQ4_PATH` | Path to `bgpq4` executable (default `/usr/bin/bgpq4`) |
| `IPP_RUNTIME_LOG_DIR` | Directory for `peer-sync.log` & `system.log` (default `/var/log/irr-prefixpilot`) |

---

## License

MIT License — Copyright (c) 2026 Alan `<alan.xiao@cionsiu.com>`
