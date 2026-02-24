#!/bin/bash
# ============================================================
# K3s - Inicializar cluster en Node 1 (192.168.200.11)
# ============================================================
# Ejecutar SOLO en node-1
# Ejecutar DESPUES de 03-prepare-nodes.sh
#
# Uso:
#   chmod +x 04-k3s-node1-init.sh
#   sudo ./04-k3s-node1-init.sh
# ============================================================

set -euo pipefail

# --- Configuracion ---
# CAMBIAR este token por algo seguro
K3S_CLUSTER_TOKEN="cisco-lab-token-cambiar-esto"

# Interfaz de management (flannel usara esta)
FLANNEL_IFACE="enp1s0"

echo "=== Instalando K3s como server init (node-1) ==="

curl -sfL https://get.k3s.io | K3S_TOKEN="${K3S_CLUSTER_TOKEN}" sh -s - server \
  --cluster-init \
  --node-name node-1 \
  --tls-san 192.168.200.11 \
  --tls-san 192.168.200.12 \
  --tls-san 192.168.200.13 \
  --tls-san 192.168.100.254 \
  --bind-address 192.168.200.11 \
  --advertise-address 192.168.200.11 \
  --node-ip 192.168.200.11 \
  --flannel-iface "${FLANNEL_IFACE}" \
  --disable=servicelb \
  --write-kubeconfig-mode 644

echo "=== Esperando a que el nodo este Ready ==="
sleep 10

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

echo "=== Estado del cluster ==="
kubectl get nodes -o wide

echo ""
echo "=== Pods del sistema ==="
kubectl get pods -n kube-system

echo ""
echo "=== Token para los otros nodos ==="
echo "Token: ${K3S_CLUSTER_TOKEN}"
echo ""
echo "=== Siguiente paso ==="
echo "Ejecutar 05-k3s-node2-join.sh en node-2"
echo "Ejecutar 06-k3s-node3-join.sh en node-3"
echo ""
echo "=== Acceso desde tu PC ==="
echo "1. Copiar /etc/rancher/k3s/k3s.yaml a tu maquina"
echo "2. Cambiar 127.0.0.1 por 192.168.100.254"
echo "3. kubectl --kubeconfig ./k3s.yaml get nodes"
