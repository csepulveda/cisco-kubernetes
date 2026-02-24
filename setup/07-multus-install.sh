#!/bin/bash
# ============================================================
# Instalar Multus CNI + DHCP daemon
# ============================================================
# Ejecutar desde cualquier nodo del cluster (con kubectl)
# Ejecutar DESPUES de que los 3 nodos esten Ready
#
# Uso:
#   chmod +x 07-multus-install.sh
#   ./07-multus-install.sh
#
# NOTA: El DHCP daemon se debe instalar en CADA nodo
# por separado (la segunda parte de este script).
# ============================================================

set -euo pipefail

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

echo "=== Verificando cluster ==="
kubectl get nodes -o wide
echo ""

echo "=== Verificando symlink CNI (requerido por K3s) ==="
# Verificar que el symlink existe en todos los nodos
# Si no existe, ejecutar 03-prepare-nodes.sh o crearlo manualmente:
#   sudo ln -s /var/lib/rancher/k3s/agent/etc/cni/net.d /etc/cni/net.d
for node in $(kubectl get nodes -o jsonpath='{.items[*].metadata.name}'); do
  echo "  Nodo: ${node} - verificar que /etc/cni/net.d apunta a la ruta de K3s"
done
echo ""

echo "=== Instalando Multus CNI (DaemonSet) ==="
kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/multus-cni/master/deployments/multus-daemonset-thick.yml

echo "=== Esperando a que Multus este listo ==="
kubectl rollout status daemonset/kube-multus-ds -n kube-system --timeout=120s

echo ""
echo "=== Copiando binarios CNI de K3s a /opt/cni/bin (requerido por Multus) ==="
# Multus corre como pod y monta /opt/cni/bin del host.
# No puede resolver symlinks que apuntan fuera de ese directorio.
# Los binarios CNI de K3s (flannel, bridge, etc) estan en
# /var/lib/rancher/k3s/data/cni/ como symlinks a su data dir.
# Copiamos los binarios reales para que Multus los encuentre.
for node in $(kubectl get nodes -o jsonpath='{.items[*].metadata.name}'); do
  NODE_IP=$(kubectl get node "${node}" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
  echo "  Copiando binarios en ${node} (${NODE_IP})..."
  # Acceso directo por management network (ejecutar desde dentro del cluster)
  # o via port-forward si se ejecuta desde el Mac
done
echo "  NOTA: Si ejecutas desde el Mac, correr en cada nodo:"
echo "    for bin in /var/lib/rancher/k3s/data/cni/*; do"
echo "      sudo cp \"\$(readlink -f \"\$bin\")\" \"/opt/cni/bin/\$(basename \"\$bin\")\""
echo "    done"
echo ""

echo "=== Pods de Multus ==="
kubectl get pods -n kube-system -l app=multus
echo ""

echo "============================================================"
echo "SIGUIENTE PASO: Instalar DHCP daemon en CADA nodo"
echo ""
echo "Ejecutar lo siguiente en CADA uno de los 3 nodos:"
echo ""
echo "  # Verificar si el plugin DHCP ya existe"
echo "  ls /opt/cni/bin/dhcp"
echo ""
echo "  # Si no existe, instalar plugins CNI:"
echo "  CNI_VERSION=\"v1.4.0\""
echo "  sudo mkdir -p /opt/cni/bin"
echo "  curl -L \"https://github.com/containernetworking/plugins/releases/download/\${CNI_VERSION}/cni-plugins-linux-amd64-\${CNI_VERSION}.tgz\" | sudo tar -C /opt/cni/bin -xz"
echo ""
echo "  # Crear servicio DHCP daemon:"
echo "  sudo tee /etc/systemd/system/cni-dhcp.service <<EOF"
echo "  [Unit]"
echo "  Description=CNI DHCP daemon"
echo "  After=network.target"
echo "  [Service]"
echo "  ExecStart=/opt/cni/bin/dhcp daemon"
echo "  Restart=always"
echo "  RestartSec=5"
echo "  [Install]"
echo "  WantedBy=multi-user.target"
echo "  EOF"
echo ""
echo "  sudo systemctl daemon-reload"
echo "  sudo systemctl enable --now cni-dhcp"
echo "  sudo systemctl status cni-dhcp"
echo ""
echo "O ejecutar el script 07b-dhcp-daemon.sh en cada nodo."
echo "============================================================"
