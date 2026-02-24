#!/bin/bash
# ============================================================
# 09 - MetalLB - Load Balancer para bare-metal K3s
# ============================================================
# Instala MetalLB y configura un pool de IPs flotantes en el
# rango de management (192.168.200.240-250).
#
# Estas IPs se asignan automaticamente a Services tipo
# LoadBalancer y migran entre nodos si uno cae.
#
# Este script tambien deshabilita ServiceLB (Klipper) de K3s
# si esta activo, ya que conflictua con MetalLB.
#
# Prerequisitos:
#   - Cluster K3s corriendo (contexto ciscolab)
#   - Acceso SSH a los nodos via port-forward del router
# ============================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
METALLB_VERSION="v0.14.9"

# SSH via port-forward del router (192.168.100.254)
ROUTER_IP="192.168.100.254"
SSH_USER="cesar"
NODE_PORTS=("2201" "2202" "2203")
NODE_NAMES=("node-1" "node-2" "node-3")

echo "================================================"
echo "  MetalLB - Setup"
echo "================================================"

# --- Paso 1: Deshabilitar ServiceLB (Klipper) si esta activo ---
echo ""
echo "[1/5] Verificando ServiceLB (Klipper)..."

SERVICELB_ACTIVE=false
if kubectl get daemonset -n kube-system 2>/dev/null | grep -q svclb; then
    SERVICELB_ACTIVE=true
fi

if [ "${SERVICELB_ACTIVE}" = true ]; then
    echo "  ServiceLB (Klipper) esta activo. Deshabilitando en todos los nodos..."
    echo ""

    for i in "${!NODE_PORTS[@]}"; do
        PORT="${NODE_PORTS[$i]}"
        NAME="${NODE_NAMES[$i]}"
        echo "  Configurando ${NAME} (puerto ${PORT})..."
        ssh -o StrictHostKeyChecking=no -p "${PORT}" "${SSH_USER}@${ROUTER_IP}" bash -s <<'REMOTE_SCRIPT'
            sudo mkdir -p /etc/rancher/k3s
            if [ -f /etc/rancher/k3s/config.yaml ]; then
                if grep -q "disable:" /etc/rancher/k3s/config.yaml; then
                    if ! grep -q "servicelb" /etc/rancher/k3s/config.yaml; then
                        sudo sed -i '/^disable:/a\  - servicelb' /etc/rancher/k3s/config.yaml
                    fi
                else
                    echo -e "\ndisable:\n  - servicelb" | sudo tee -a /etc/rancher/k3s/config.yaml > /dev/null
                fi
            else
                echo -e "disable:\n  - servicelb" | sudo tee /etc/rancher/k3s/config.yaml > /dev/null
            fi
REMOTE_SCRIPT
        echo "  ✓ ${NAME} configurado"
    done

    echo ""
    echo "  Reiniciando K3s en todos los nodos (secuencial para mantener quorum)..."
    for i in "${!NODE_PORTS[@]}"; do
        PORT="${NODE_PORTS[$i]}"
        NAME="${NODE_NAMES[$i]}"
        echo "  Reiniciando ${NAME}..."
        ssh -o StrictHostKeyChecking=no -p "${PORT}" "${SSH_USER}@${ROUTER_IP}" \
            "sudo systemctl restart k3s"
        sleep 10
    done

    echo "  Esperando a que los nodos se reconecten..."
    sleep 10
    kubectl wait --for=condition=Ready nodes --all --timeout=120s
    echo "  ✓ Todos los nodos listos"

    # Limpiar pods svclb residuales
    echo "  Limpiando pods svclb residuales..."
    kubectl delete daemonset -n kube-system -l svccontroller.k3s.cattle.io/svcname 2>/dev/null || true
    echo "  ✓ ServiceLB deshabilitado"
else
    echo "  ✓ ServiceLB no detectado (ya deshabilitado)"
fi

# --- Paso 2: Instalar MetalLB ---
echo ""
echo "[2/5] Instalando MetalLB ${METALLB_VERSION}..."
kubectl apply -f "https://raw.githubusercontent.com/metallb/metallb/${METALLB_VERSION}/config/manifests/metallb-native.yaml"

echo "  Esperando a que MetalLB este listo..."
kubectl -n metallb-system rollout status deployment/controller --timeout=120s
kubectl -n metallb-system rollout status daemonset/speaker --timeout=120s
echo "  ✓ MetalLB instalado"

# --- Paso 3: Configurar IP pool ---
echo ""
echo "[3/5] Configurando IP pool (192.168.200.240-250)..."

echo "  Esperando CRDs de MetalLB..."
for i in $(seq 1 30); do
    if kubectl get crd ipaddresspools.metallb.io >/dev/null 2>&1; then
        break
    fi
    sleep 2
done

kubectl apply -f "${SCRIPT_DIR}/09-metallb-pool.yaml"
echo "  ✓ IP pool configurado"

# --- Paso 4: Verificar Traefik recibe IP flotante ---
echo ""
echo "[4/5] Verificando que Traefik reciba IP flotante..."
echo "  Esperando asignacion de IP..."
TRAEFIK_IP=""
for i in $(seq 1 30); do
    TRAEFIK_IP=$(kubectl get svc -n kube-system traefik -o jsonpath='{.status.loadBalancer.ingress[0].ip}' 2>/dev/null)
    if [ -n "${TRAEFIK_IP}" ]; then
        break
    fi
    sleep 2
done

if [ -n "${TRAEFIK_IP}" ]; then
    echo "  ✓ Traefik recibio IP flotante: ${TRAEFIK_IP}"
else
    echo "  ⚠ Traefik aun no tiene EXTERNAL-IP (puede tardar unos segundos mas)"
fi

# --- Paso 5: Resumen ---
echo ""
echo "[5/5] Estado final..."
kubectl get pods -n metallb-system
echo ""
kubectl get ipaddresspool -n metallb-system
echo ""
kubectl get svc -n kube-system traefik

echo ""
echo "================================================"
echo "  MetalLB Setup completado"
echo "================================================"
echo ""
echo "IPs flotantes disponibles: 192.168.200.240 - 192.168.200.250"
echo "ServiceLB (Klipper):       deshabilitado"
echo ""
echo "Siguiente paso: ejecutar 10-registry-setup.sh"
echo ""
