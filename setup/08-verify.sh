#!/bin/bash
# ============================================================
# Verificacion completa del cluster
# ============================================================
# Ejecutar desde cualquier nodo del cluster
#
# Uso:
#   chmod +x 08-verify.sh
#   ./08-verify.sh
# ============================================================

export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

echo "============================================================"
echo "1. NODOS DEL CLUSTER"
echo "============================================================"
kubectl get nodes -o wide
echo ""

echo "============================================================"
echo "2. PODS DEL SISTEMA"
echo "============================================================"
kubectl get pods -n kube-system -o wide
echo ""

echo "============================================================"
echo "3. MULTUS CNI"
echo "============================================================"
kubectl get pods -n kube-system -l app=multus
echo ""

echo "============================================================"
echo "4. DHCP DAEMON (local)"
echo "============================================================"
systemctl is-active cni-dhcp && echo "DHCP daemon: ACTIVO" || echo "DHCP daemon: INACTIVO"
echo ""

echo "============================================================"
echo "5. MODULOS DE KERNEL"
echo "============================================================"
for mod in br_netfilter overlay 8021q; do
  lsmod | grep -q "$mod" && echo "$mod: CARGADO" || echo "$mod: FALTA"
done
echo ""

echo "============================================================"
echo "6. INTERFACES DE RED"
echo "============================================================"
echo "--- NIC1 (management) ---"
ip -brief addr show enp1s0 2>/dev/null || echo "enp1s0 no encontrada (verificar nombre)"
echo ""
echo "--- NIC2 (trunk, debe estar UP sin IP) ---"
ip -brief addr show enp2s0 2>/dev/null || echo "enp2s0 no encontrada (verificar nombre)"
echo ""

echo "============================================================"
echo "7. CONECTIVIDAD"
echo "============================================================"
echo "--- Gateway (router 4331) ---"
ping -c 1 -W 2 192.168.200.1 > /dev/null 2>&1 && echo "192.168.200.1: OK" || echo "192.168.200.1: FALLO"

echo "--- Switch ---"
ping -c 1 -W 2 192.168.200.2 > /dev/null 2>&1 && echo "192.168.200.2: OK" || echo "192.168.200.2: FALLO"

echo "--- Internet ---"
ping -c 1 -W 2 8.8.8.8 > /dev/null 2>&1 && echo "Internet: OK" || echo "Internet: FALLO"

echo "--- DNS ---"
nslookup google.com > /dev/null 2>&1 && echo "DNS: OK" || echo "DNS: FALLO"
echo ""

echo "============================================================"
echo "8. RESTCONF DEL ROUTER"
echo "============================================================"
curl -sk -o /dev/null -w "HTTP %{http_code}" \
  -u admin:Cisco4331Lab! \
  https://192.168.200.1/restconf \
  -H "Accept: application/yang-data+json" 2>/dev/null
echo ""
echo ""

echo "============================================================"
echo "9. TEST MULTUS (crear pod con 2 interfaces)"
echo "============================================================"
echo "Para probar Multus manualmente:"
echo ""
echo "  kubectl apply -f - <<EOF"
echo "  apiVersion: k8s.cni.cncf.io/v1"
echo "  kind: NetworkAttachmentDefinition"
echo "  metadata:"
echo "    name: test-macvlan"
echo "  spec:"
echo "    config: |"
echo "      {"
echo "        \"cniVersion\": \"0.3.1\","
echo "        \"type\": \"macvlan\","
echo "        \"master\": \"enp2s0\","
echo "        \"mode\": \"bridge\","
echo "        \"ipam\": {"
echo "          \"type\": \"static\","
echo "          \"addresses\": [{\"address\": \"172.16.99.10/24\"}]"
echo "        }"
echo "      }"
echo "  EOF"
echo ""
echo "  kubectl run test-multus --image=nicolaka/netshoot --restart=Never \\"
echo "    --overrides='{\"metadata\":{\"annotations\":{\"k8s.v1.cni.cncf.io/networks\":\"test-macvlan\"}}}' \\"
echo "    -- sleep 3600"
echo ""
echo "  kubectl exec test-multus -- ip addr show"
echo "  # Debe mostrar eth0 (flannel) + net1 (macvlan)"
echo ""
echo "  # Limpiar:"
echo "  kubectl delete pod test-multus"
echo "  kubectl delete net-attach-def test-macvlan"
echo ""
echo "============================================================"
echo "VERIFICACION COMPLETA"
echo "============================================================"
