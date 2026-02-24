#!/bin/bash
# ============================================================
# 10 - Registry local para imagenes de contenedores
# ============================================================
# Despliega un registry Docker dentro del cluster K3s
# con IP flotante via MetalLB (192.168.200.240).
#
# Flujo de red:
#   Mac (docker push) → 192.168.100.254:5000 → NAT → 192.168.200.240:5000 (MetalLB) → registry pod:5000
#
# Si el nodo que tiene el registry cae, MetalLB migra la IP
# automaticamente a otro nodo.
#
# Prerequisitos:
#   - Cluster K3s corriendo (contexto ciscolab)
#   - MetalLB instalado (ejecutar 09-metallb-setup.sh primero)
#   - Router con port-forward configurado (ver 01-router-4331-base.conf)
#   - Docker Desktop con 192.168.100.254:5000 en insecure registries
# ============================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REGISTRY_HOST="192.168.100.254:5000"
REGISTRY_LB_IP="192.168.200.241"

# SSH via port-forward del router (192.168.100.254)
ROUTER_IP="192.168.100.254"
SSH_USER="cesar"
NODE_PORTS=("2201" "2202" "2203")
NODE_NAMES=("node-1" "node-2" "node-3")

echo "================================================"
echo "  Registry Local - Setup (MetalLB)"
echo "================================================"

# --- Paso 1: Verificar MetalLB ---
echo ""
echo "[1/5] Verificando MetalLB..."
if ! kubectl get deployment -n metallb-system controller >/dev/null 2>&1; then
    echo "  ✗ MetalLB no esta instalado. Ejecutar primero:"
    echo "    ./09-metallb-setup.sh"
    exit 1
fi
echo "  ✓ MetalLB detectado"

# --- Paso 2: Aplicar manifests ---
echo ""
echo "[2/5] Aplicando manifests del registry..."
kubectl apply -f "${SCRIPT_DIR}/10-registry.yaml"

# --- Paso 3: Esperar a que el registry este listo ---
echo ""
echo "[3/5] Esperando a que el registry pod este listo..."
kubectl -n registry rollout status deployment/registry --timeout=120s
echo "  ✓ Registry pod corriendo"

# Esperar IP flotante asignada
echo "  Esperando IP flotante de MetalLB..."
EXTERNAL_IP=""
for i in $(seq 1 30); do
    EXTERNAL_IP=$(kubectl get svc -n registry registry -o jsonpath='{.status.loadBalancer.ingress[0].ip}' 2>/dev/null)
    if [ -n "${EXTERNAL_IP}" ]; then
        break
    fi
    sleep 2
done

if [ -z "${EXTERNAL_IP}" ]; then
    echo "  ✗ No se asigno IP flotante. Verificar MetalLB."
    exit 1
fi
echo "  ✓ IP flotante asignada: ${EXTERNAL_IP}"

# --- Paso 4: Configurar nodos para confiar en el registry insecure ---
echo ""
echo "[4/5] Configurando nodos para registry insecure..."

for i in "${!NODE_PORTS[@]}"; do
    PORT="${NODE_PORTS[$i]}"
    NAME="${NODE_NAMES[$i]}"
    echo "  Configurando ${NAME} (puerto ${PORT})..."
    ssh -o StrictHostKeyChecking=no -p "${PORT}" "${SSH_USER}@${ROUTER_IP}" \
        "sudo tee /etc/rancher/k3s/registries.yaml > /dev/null" <<EOF
mirrors:
  "${REGISTRY_HOST}":
    endpoint:
      - "http://${REGISTRY_LB_IP}:5000"
  "${REGISTRY_LB_IP}:5000":
    endpoint:
      - "http://${REGISTRY_LB_IP}:5000"
EOF
    echo "  ✓ ${NAME} configurado"
done

echo "  Reiniciando K3s para aplicar registries.yaml..."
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

# --- Paso 5: Verificar ---
echo ""
echo "[5/5] Verificando registry..."

# Verificar via IP flotante (desde dentro de la red management)
if curl -s --connect-timeout 5 "http://${REGISTRY_LB_IP}:5000/v2/_catalog" > /dev/null 2>&1; then
    echo "  ✓ Registry accesible via IP flotante ${REGISTRY_LB_IP}:5000"
else
    echo "  ⚠ Registry no accesible via ${REGISTRY_LB_IP}:5000 (puede ser normal desde el Mac)"
fi

# Verificar desde el Mac via NAT
if curl -s --connect-timeout 5 "http://${REGISTRY_HOST}/v2/_catalog" > /dev/null 2>&1; then
    echo "  ✓ Registry accesible desde el Mac en ${REGISTRY_HOST}"
else
    echo "  ⚠ Registry NO accesible desde ${REGISTRY_HOST}"
    echo "    Verificar:"
    echo "    1. Router tiene port-forward: ip nat inside source static tcp ${REGISTRY_LB_IP} 5000 interface GigabitEthernet0/0/1 5000"
    echo "    2. Docker Desktop tiene ${REGISTRY_HOST} en insecure registries"
fi

echo ""
echo "================================================"
echo "  Setup completado"
echo "================================================"
echo ""
echo "Registry IP flotante: ${REGISTRY_LB_IP}:5000"
echo "Registry desde Mac:   ${REGISTRY_HOST}"
echo ""
echo "Recordar configurar Docker Desktop:"
echo "  Settings → Docker Engine → agregar a insecure-registries:"
echo '  { "insecure-registries": ["192.168.100.254:5000"] }'
echo ""
echo "Para probar push:"
echo "  docker pull nginx:alpine"
echo "  docker tag nginx:alpine ${REGISTRY_HOST}/test-nginx:latest"
echo "  docker push ${REGISTRY_HOST}/test-nginx:latest"
echo "  curl http://${REGISTRY_HOST}/v2/_catalog"
echo ""
