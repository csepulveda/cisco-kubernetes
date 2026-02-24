#!/bin/bash
# ============================================================
# Preparacion de nodos - Ejecutar en los 3 nodos
# ============================================================
# Uso:
#   chmod +x 03-prepare-nodes.sh
#   sudo ./03-prepare-nodes.sh
#
# Ejecutar DESPUES de:
#   1. Instalar Ubuntu 24.04
#   2. Copiar el netplan correspondiente (node-1/2/3.yaml)
#   3. Aplicar netplan (sudo netplan apply)
#   4. Verificar internet (ping 8.8.8.8)
# ============================================================

set -euo pipefail

echo "=== Actualizando sistema ==="
apt update && apt upgrade -y

echo "=== Instalando dependencias ==="
apt install -y curl open-iscsi nfs-common

echo "=== Deshabilitando swap ==="
swapoff -a
sed -i '/ swap / s/^\(.*\)$/#\1/g' /etc/fstab

echo "=== Cargando modulos de kernel ==="
cat <<EOF > /etc/modules-load.d/k8s.conf
br_netfilter
overlay
8021q
EOF

modprobe br_netfilter
modprobe overlay
modprobe 8021q

echo "=== Configurando sysctl ==="
cat <<EOF > /etc/sysctl.d/k8s.conf
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
EOF

sysctl --system

echo "=== Creando symlink CNI para Multus ==="
# K3s guarda la config CNI en una ruta no estandar.
# Multus busca en /etc/cni/net.d/ pero K3s la pone en:
#   /var/lib/rancher/k3s/agent/etc/cni/net.d/
# Sin este symlink, Multus falla con:
#   "failed to find the primary CNI plugin"
# Usamos ln -sfn para reemplazar si ya existe (evita net.d/net.d/)
mkdir -p /etc/cni
rm -rf /etc/cni/net.d
ln -sfn /var/lib/rancher/k3s/agent/etc/cni/net.d /etc/cni/net.d
echo "Symlink creado: /etc/cni/net.d -> /var/lib/rancher/k3s/agent/etc/cni/net.d"
ls -la /etc/cni/

echo "=== Preparando /opt/cni/bin para Multus ==="
# Multus corre como pod y monta /opt/cni/bin del host.
# Necesita encontrar los binarios CNI de K3s (flannel, bridge, etc) ahi.
# K3s los pone en /var/lib/rancher/k3s/data/cni/ como symlinks.
# Como Multus no puede resolver symlinks fuera de su mount, copiamos los
# binarios reales despues de instalar K3s.
# NOTA: Este paso se completa post-K3s con:
#   for bin in /var/lib/rancher/k3s/data/cni/*; do
#     sudo cp "$(readlink -f "$bin")" "/opt/cni/bin/$(basename "$bin")"
#   done
mkdir -p /opt/cni/bin

echo "=== Activando NIC2 (trunk) ==="
# Ajustar el nombre de la interfaz si es diferente
TRUNK_NIC="enp2s0"
ip link set "${TRUNK_NIC}" up

echo "=== Verificando ==="
echo ""
echo "Modulos cargados:"
lsmod | grep -E "br_netfilter|overlay|8021q"
echo ""
echo "Interfaces de red:"
ip -brief addr show
echo ""
echo "Gateway:"
ip route | grep default
echo ""
echo "Internet:"
ping -c 2 8.8.8.8 && echo "OK" || echo "FALLO - verificar router y NAT"
echo ""
echo "=== Nodo preparado. Continuar con la instalacion de K3s ==="
