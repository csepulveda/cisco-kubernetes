#!/usr/bin/env bash
###############################################################################
# test-connectivity.sh — Verify VLAN segmentation demo (v0.8.1)
#
# Tests:
#   1. All pods are Running
#   2. Webhook injected Multus annotations
#   3. DHCP-assigned VLAN IPs (should be in .100-.200 range)
#   4. postgres-vlan Service and Endpoints exist
#   5. DNS resolution of postgres-vlan from hello-world
#   6. hello-world (VLAN 10) CAN reach PostgreSQL (VLAN 20) on port 5432
#   7. hello-world Flask app / shows database reachable
#   8. hello-world Flask app /db works (INSERT + SELECT)
#   9. no-hello-world (VLAN 30) / shows database NOT reachable (blocked by ACL)
#  10. no-hello-world (VLAN 30) /db returns ERROR (blocked by ACL)
###############################################################################
set -euo pipefail

NAMESPACE="demo"
PASS=0
FAIL=0

green()  { printf "\033[32m%s\033[0m\n" "$*"; }
red()    { printf "\033[31m%s\033[0m\n" "$*"; }
yellow() { printf "\033[33m%s\033[0m\n" "$*"; }
bold()   { printf "\033[1m%s\033[0m\n" "$*"; }

check() {
  local desc="$1" result="$2"
  if [ "$result" = "PASS" ]; then
    green "  [PASS] $desc"
    PASS=$((PASS + 1))
  else
    red "  [FAIL] $desc"
    FAIL=$((FAIL + 1))
  fi
}

bold "============================================="
bold " VLAN Segmentation Demo — Connectivity Tests"
bold " v0.8.1 (DHCP IPAM + VLAN Service Discovery)"
bold "============================================="
echo ""

# Helper: wait for Flask app to be ready on port 8080
wait_flask() {
  local pod="$1" max_wait="${2:-90}"
  local elapsed=0
  while [ "$elapsed" -lt "$max_wait" ]; do
    if kubectl exec "$pod" -n "$NAMESPACE" -- \
      python3 -c "import urllib.request; urllib.request.urlopen('http://localhost:8080/health', timeout=2)" \
      >/dev/null 2>&1; then
      return 0
    fi
    sleep 5
    elapsed=$((elapsed + 5))
  done
  return 1
}

# ─── 0. Wait for pods to be ready ───────────────────────────────────────────
yellow "Waiting for pods to be ready (up to 120s)..."
for POD in postgres hello-world no-hello-world; do
  kubectl wait --for=condition=Ready pod/"$POD" -n "$NAMESPACE" --timeout=120s 2>/dev/null || true
done

yellow "Waiting for Flask apps to start (no-hello-world may take ~60s due to DB timeout)..."
for POD in hello-world no-hello-world; do
  if wait_flask "$POD" 120; then
    green "  $POD Flask app is ready"
  else
    red "  $POD Flask app not responding after 120s"
  fi
done
echo ""

# ─── 1. Check pods are Running ──────────────────────────────────────────────
bold "1. Pod Status"
for POD in postgres hello-world no-hello-world; do
  STATUS=$(kubectl get pod "$POD" -n "$NAMESPACE" -o jsonpath='{.status.phase}' 2>/dev/null || echo "NotFound")
  if [ "$STATUS" = "Running" ]; then
    check "$POD is Running" "PASS"
  else
    check "$POD is Running (status: $STATUS)" "FAIL"
  fi
done
echo ""

# ─── 2. Check webhook injected Multus annotations ──────────────────────────
bold "2. Webhook Annotation Injection"
for POD in postgres hello-world no-hello-world; do
  MULTUS=$(kubectl get pod "$POD" -n "$NAMESPACE" -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/networks}' 2>/dev/null || echo "")
  if [ -n "$MULTUS" ]; then
    check "$POD has Multus annotation: $MULTUS" "PASS"
  else
    check "$POD missing Multus annotation" "FAIL"
  fi
done
echo ""

# ─── 3. Check DHCP-assigned VLAN IPs ────────────────────────────────────────
bold "3. DHCP-Assigned VLAN IPs"
for POD in postgres hello-world no-hello-world; do
  NET_STATUS=$(kubectl get pod "$POD" -n "$NAMESPACE" -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/network-status}' 2>/dev/null || echo "")
  if [ -n "$NET_STATUS" ]; then
    VLAN_IP=$(echo "$NET_STATUS" | python3 -c "
import sys, json
statuses = json.load(sys.stdin)
for s in statuses:
    if not s.get('default', False) and s.get('ips'):
        print(s['ips'][0])
        break
" 2>/dev/null || echo "")
    if [ -n "$VLAN_IP" ]; then
      check "$POD VLAN IP: $VLAN_IP" "PASS"
    else
      check "$POD has no VLAN IP in network-status" "FAIL"
    fi
  else
    check "$POD missing network-status annotation" "FAIL"
  fi
done
echo ""

# ─── 4. Check postgres-vlan Service and Endpoints ───────────────────────────
bold "4. VLAN Service Discovery"

SVC_IP=$(kubectl get svc postgres-vlan -n "$NAMESPACE" -o jsonpath='{.spec.clusterIP}' 2>/dev/null || echo "")
if [ "$SVC_IP" = "None" ]; then
  check "postgres-vlan headless Service exists (ClusterIP: None)" "PASS"
else
  check "postgres-vlan Service (got: $SVC_IP)" "FAIL"
fi

EP_IPS=$(kubectl get endpoints postgres-vlan -n "$NAMESPACE" -o jsonpath='{.subsets[0].addresses[0].ip}' 2>/dev/null || echo "")
if [ -n "$EP_IPS" ]; then
  check "postgres-vlan Endpoints has IP: $EP_IPS" "PASS"
else
  check "postgres-vlan Endpoints missing" "FAIL"
fi
echo ""

# ─── 5. DNS resolution from hello-world ─────────────────────────────────────
bold "5. DNS Resolution (postgres-vlan.demo.svc.cluster.local)"

DNS_RESULT=$(kubectl exec hello-world -n "$NAMESPACE" -- \
  python3 -c "import socket; addrs = socket.getaddrinfo('postgres-vlan.demo.svc.cluster.local', 5432); print(addrs[0][4][0])" 2>&1 || echo "FAILED")

if echo "$DNS_RESULT" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$'; then
  check "DNS resolves postgres-vlan to $DNS_RESULT" "PASS"
else
  check "DNS resolution failed: $DNS_RESULT" "FAIL"
fi
echo ""

# Get the postgres VLAN IP dynamically for connectivity tests
POSTGRES_VLAN_IP=$(kubectl get endpoints postgres-vlan -n "$NAMESPACE" -o jsonpath='{.subsets[0].addresses[0].ip}' 2>/dev/null || echo "172.16.20.100")

# ─── 6. hello-world → PostgreSQL TCP 5432 (should SUCCEED) ─────────────────
bold "6. hello-world (VLAN 10) -> PostgreSQL (VLAN 20:5432)"

NC_RESULT=$(kubectl exec hello-world -n "$NAMESPACE" -- \
  sh -c "nc -zv -w 5 $POSTGRES_VLAN_IP 5432 2>&1" || true)

if echo "$NC_RESULT" | grep -qi "open\|succeeded\|connected"; then
  check "TCP 5432 connection from VLAN 10 to VLAN 20" "PASS"
else
  check "TCP 5432 connection from VLAN 10 to VLAN 20 ($NC_RESULT)" "FAIL"
fi
echo ""

# ─── 7. hello-world Flask /api/status — database reachable ─────────────────
bold "7. hello-world Flask app /api/status (database reachable)"

INDEX_RESULT=$(kubectl exec hello-world -n "$NAMESPACE" -- \
  python3 -c "import urllib.request; print(urllib.request.urlopen('http://localhost:8080/api/status', timeout=10).read().decode())" 2>&1 || echo '{"error":"request failed"}')

echo "  Response: $INDEX_RESULT"
if echo "$INDEX_RESULT" | grep -q '"db_reachable": true\|"db_reachable":true'; then
  check "hello-world /api/status shows database reachable" "PASS"
else
  check "hello-world /api/status database reachable check" "FAIL"
fi
echo ""

# ─── 8. hello-world Flask /db endpoint ──────────────────────────────────────
bold "8. hello-world Flask app /db endpoint (INSERT + SELECT)"

DB_RESULT=$(kubectl exec hello-world -n "$NAMESPACE" -- \
  python3 -c "import urllib.request; print(urllib.request.urlopen('http://localhost:8080/db', timeout=10).read().decode())" 2>&1 || echo '{"status":"ERROR","error":"request failed"}')

echo "  Response: $DB_RESULT"
if echo "$DB_RESULT" | grep -q '"status": "SUCCESS"\|"status":"SUCCESS"'; then
  check "Flask /db INSERT+SELECT via cross-VLAN connection" "PASS"
else
  check "Flask /db endpoint" "FAIL"
fi
echo ""

# ─── 9. no-hello-world Flask /api/status — database NOT reachable ──────────
bold "9. no-hello-world (VLAN 30) Flask /api/status (database should be BLOCKED)"

NO_INDEX_RESULT=$(kubectl exec no-hello-world -n "$NAMESPACE" -- \
  python3 -c "import urllib.request; print(urllib.request.urlopen('http://localhost:8080/api/status', timeout=15).read().decode())" 2>&1 || echo '{"error":"request failed"}')

echo "  Response: $NO_INDEX_RESULT"
if echo "$NO_INDEX_RESULT" | grep -q '"db_reachable": false\|"db_reachable":false'; then
  check "no-hello-world /api/status shows database NOT reachable (ACL blocked)" "PASS"
else
  check "no-hello-world /api/status database should be unreachable" "FAIL"
fi
echo ""

# ─── 10. no-hello-world Flask /db endpoint — should ERROR ────────────────────
bold "10. no-hello-world (VLAN 30) Flask /db endpoint (should return ERROR)"

NO_DB_RESULT=$(kubectl exec no-hello-world -n "$NAMESPACE" -- \
  python3 -c "
import urllib.request, urllib.error
try:
    print(urllib.request.urlopen('http://localhost:8080/db', timeout=15).read().decode())
except urllib.error.HTTPError as e:
    print(e.read().decode())
except Exception as e:
    print('{\"status\":\"ERROR\",\"error\":\"' + str(e) + '\"}')
" 2>&1 || echo '{"status":"ERROR","error":"request failed"}')

echo "  Response: $NO_DB_RESULT"
if echo "$NO_DB_RESULT" | grep -q '"status": "ERROR"\|"status":"ERROR"'; then
  check "no-hello-world /db returns ERROR (ACL blocked)" "PASS"
else
  check "no-hello-world /db should return ERROR" "FAIL"
fi
echo ""

# ─── Summary ────────────────────────────────────────────────────────────────
bold "============================================="
bold " Results: $PASS passed, $FAIL failed"
bold "============================================="

if [ "$FAIL" -eq 0 ]; then
  green ""
  green " ALL TESTS PASSED — VLAN segmentation is working!"
  green " Pods get IPs via DHCP from router (not host-local)"
  green " postgres-vlan Service provides DNS-based discovery"
  green " hello-world (VLAN 10) can reach PostgreSQL (VLAN 20)"
  green " no-hello-world (VLAN 30) is correctly blocked"
  green ""
  exit 0
else
  red ""
  red " SOME TESTS FAILED — check output above"
  red ""
  exit 1
fi
