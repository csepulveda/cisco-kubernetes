#!/bin/bash
# ============================================================
# Instalar DHCP daemon para CNI - Ejecutar en CADA nodo
# ============================================================
# Necesario para que macvlan pueda solicitar IPs via DHCP
# al router 4331.
#
# Uso:
#   chmod +x 07b-dhcp-daemon.sh
#   sudo ./07b-dhcp-daemon.sh
# ============================================================

set -euo pipefail

CNI_VERSION="v1.4.0"

echo "=== Verificando si el plugin DHCP ya existe ==="
if [ -f /opt/cni/bin/dhcp ]; then
  echo "Plugin DHCP ya existe en /opt/cni/bin/dhcp"
else
  echo "=== Instalando CNI plugins ==="
  mkdir -p /opt/cni/bin
  curl -L "https://github.com/containernetworking/plugins/releases/download/${CNI_VERSION}/cni-plugins-linux-amd64-${CNI_VERSION}.tgz" | tar -C /opt/cni/bin -xz
  echo "Plugins instalados"
fi

echo "=== Creando servicio systemd para DHCP daemon ==="
cat <<EOF > /etc/systemd/system/cni-dhcp.service
[Unit]
Description=CNI DHCP daemon
After=network.target

[Service]
ExecStart=/opt/cni/bin/dhcp daemon
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now cni-dhcp

echo "=== Estado del servicio ==="
systemctl status cni-dhcp --no-pager

echo ""
echo "=== DHCP daemon instalado y corriendo ==="
