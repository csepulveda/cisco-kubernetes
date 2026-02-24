#!/bin/bash
# ============================================================
# K3s - Unir Node 3 al cluster (192.168.200.13)
# ============================================================
# Ejecutar SOLO en node-3
# Ejecutar DESPUES de que node-1 este Ready
#
# Uso:
#   chmod +x 06-k3s-node3-join.sh
#   sudo ./06-k3s-node3-join.sh
# ============================================================

set -euo pipefail

# --- Configuracion ---
# DEBE ser el mismo token que en node-1
K3S_CLUSTER_TOKEN="cisco-lab-token-cambiar-esto"

# Interfaz de management (flannel usara esta)
# Node 3: NIC interna es enp1s0f0 (Realtek 1G onboard)
FLANNEL_IFACE="enp1s0f0"

echo "=== Verificando conectividad con node-1 ==="
if ! curl -sk https://192.168.200.11:6443 > /dev/null 2>&1; then
  echo "ERROR: No se puede conectar a node-1 (192.168.200.11:6443)"
  echo "Verificar que K3s esta corriendo en node-1"
  exit 1
fi
echo "OK - node-1 accesible"

echo "=== Instalando K3s como server (node-3) ==="

curl -sfL https://get.k3s.io | K3S_TOKEN="${K3S_CLUSTER_TOKEN}" sh -s - server \
  --server https://192.168.200.11:6443 \
  --node-name node-3 \
  --tls-san 192.168.200.11 \
  --tls-san 192.168.200.12 \
  --tls-san 192.168.200.13 \
  --tls-san 192.168.100.254 \
  --bind-address 192.168.200.13 \
  --advertise-address 192.168.200.13 \
  --node-ip 192.168.200.13 \
  --flannel-iface "${FLANNEL_IFACE}" \
  --disable=servicelb \
  --write-kubeconfig-mode 644

echo "=== Esperando a que el nodo este Ready ==="
sleep 15

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

echo "=== Estado del cluster ==="
kubectl get nodes -o wide
