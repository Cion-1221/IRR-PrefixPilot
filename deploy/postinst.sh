#!/bin/sh
# // Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
set -e

if ! id -u prefixpilot >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin prefixpilot
fi

mkdir -p /etc/irr-prefixpilot /var/log/irr-prefixpilot
chown -R root:prefixpilot /etc/irr-prefixpilot
chmod 0750 /etc/irr-prefixpilot
if [ -f /etc/irr-prefixpilot/config.yaml ]; then
    chmod 0640 /etc/irr-prefixpilot/config.yaml
fi
chown -R prefixpilot:prefixpilot /var/log/irr-prefixpilot
chmod 0750 /var/log/irr-prefixpilot

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload >/dev/null 2>&1 || true
fi

exit 0
