# Example: VLAN Segmentation Demo

End-to-end demo that uses the cisco-restconf-operator to enforce network segmentation between Kubernetes pods via Cisco router ACLs. Pods get IPs from the router's DHCP server and use DNS for cross-VLAN service discovery.

## Architecture

```
┌──────────────────────────────────────────────────────────────┐
│  Namespace: demo                                              │
│                                                               │
│  ┌──────────────┐    ┌──────────────┐    ┌───────────────┐   │
│  │ hello-world  │    │  PostgreSQL  │    │ no-hello-world│   │
│  │  (Flask)     │    │   (pg:16)    │    │  (Flask)      │   │
│  │ net1: VLAN10 │    │ net1: VLAN20 │    │ net1: VLAN30  │   │
│  │ 172.16.10.x  │    │ 172.16.20.x  │    │ 172.16.30.x   │   │
│  └──────┬───────┘    └──────┬───────┘    └──────┬────────┘   │
└─────────┼──────────────────┼──────────────────┼──────────────┘
          │ macvlan          │ macvlan          │ macvlan
          │ enp2s0.10        │ enp2s0.20        │ enp2s0.30
          └─────────┬────────┴─────────┬────────┘
                    │  trunk (802.1Q)  │
             ┌──────┴──────────────────┴───────┐
             │  Router GigabitEthernet0/0/0     │
             │                                  │
             │  VLAN10_ACL: permit tcp →20:5432 │
             │  VLAN20_ACL: permit established  │
             │  VLAN30_ACL: deny → 10,20        │
             │                                  │
             │  DHCP pools: .100-.200 per VLAN  │
             └─────────────────────────────────┘
```

**Expected results:**
- **hello-world** (VLAN 10) -> PostgreSQL (VLAN 20:5432) -- **ALLOWED**
- **no-hello-world** (VLAN 30) -> PostgreSQL (VLAN 20:5432) -- **BLOCKED**

**Networking:**
- Pods get IPs via DHCP from the router (range .100-.200)
- PostgreSQL is discoverable via DNS: `postgres-vlan.demo.svc.cluster.local`
- Cross-VLAN traffic is routed through the Cisco router where ACLs are enforced
- CNI plugin chain: `macvlan + dhcp + sbr + vlan-route`

## Prerequisites

- Operator v0.8.0+ deployed with CiscoRouterConfig pointing to your router
- Multus CNI installed (DaemonSet running on all nodes)
- Trunk NIC `enp2s0` on all worker nodes connected to the switch
- Private registry at `192.168.100.254:5000` (or change image references)

## Files

| File | Description |
|------|-------------|
| `hello-world/` | Flask app source, Dockerfile, requirements |
| `00-vlans.yaml` | 3 CiscoVLAN CRs (VLAN 10, 20, 30) |
| `01-policy.yaml` | VLANPolicy: VLAN 10 -> VLAN 20 on TCP 5432 |
| `04-apps.yaml` | PostgreSQL + hello-world + no-hello-world pods |
| `test-connectivity.sh` | Automated verification script (10 tests) |

## What the Operator Does Automatically

When you create CiscoVLAN resources, the operator automatically:

1. **Configures the router** -- creates subinterfaces (with `ip nat inside`), DHCP pools, DHCP excluded-addresses, and ACLs via RESTCONF
2. **Creates NADs** -- NetworkAttachmentDefinitions with `macvlan + dhcp + sbr + vlan-route` plugin chain
3. **Creates VLAN interfaces on nodes** -- via DaemonSet that reads a ConfigMap
4. **Installs CNI plugins** -- init container copies `dhcp` and `vlan-route` binaries to each node
5. **Runs DHCP daemon** -- sidecar container on each node handles DHCP requests from pods
6. **Injects Multus annotations** -- mutating webhook adds `k8s.v1.cni.cncf.io/networks` to pods with `cisco.io/vlan`
7. **Creates VLAN Services** -- pods with `cisco.io/vlan-service: "true"` get a headless Service for DNS discovery

## Step-by-Step

### 0. Build and push the hello-world image

```bash
cd operator/
docker build --platform linux/amd64 -t 192.168.100.254:5000/hello-world:v1 example/hello-world/
docker push 192.168.100.254:5000/hello-world:v1
```

### 1. Create VLANs on the router

```bash
kubectl apply -f example/00-vlans.yaml
```

Wait for all three VLANs to reach `Active` state:

```bash
kubectl get ciscovlans -w
# NAME      VLAN-ID   CIDR              GATEWAY        STATE    PODS   AGE
# vlan-10   10        172.16.10.0/24    172.16.10.1    Active   0      10s
# vlan-20   20        172.16.20.0/24    172.16.20.1    Active   0      10s
# vlan-30   30        172.16.30.0/24    172.16.30.1    Active   0      10s
```

The operator automatically creates NADs, updates the ConfigMap, and the DaemonSet creates VLAN interfaces on nodes.

Verify:
```bash
kubectl get nad -n cisco-operator-system
kubectl get configmap cisco-vlan-interfaces -n cisco-operator-system -o yaml
```

### 2. Apply the VLAN policy

```bash
kubectl apply -f example/01-policy.yaml
```

Wait for the policy to reach `Applied` state:

```bash
kubectl get vlanpolicies -w
# NAME        SOURCE    DESTINATION   STATE     ACL-ENTRIES   AGE
# app-to-db   vlan-10   vlan-20       Applied   2             5s
```

### 3. Deploy applications

```bash
kubectl apply -f example/04-apps.yaml
```

The mutating webhook automatically injects Multus annotations. Pods only need `cisco.io/vlan`.

Wait for all pods to be Running:

```bash
kubectl get pods -n demo -w
# NAME              READY   STATUS    RESTARTS   AGE
# postgres          1/1     Running   0          30s
# hello-world       1/1     Running   0          30s
# no-hello-world    1/1     Running   0          30s
```

Verify DHCP-assigned IPs:
```bash
kubectl exec hello-world -n demo -- ip addr show net1
# inet 172.16.10.x/24  (DHCP-assigned from router)
```

Verify VLAN Service:
```bash
kubectl get svc postgres-vlan -n demo
kubectl get endpoints postgres-vlan -n demo
# ENDPOINTS: 172.16.20.x:5432
```

### 4. Run the test

```bash
bash example/test-connectivity.sh
```

Expected output:

```
=============================================
 VLAN Segmentation Demo — Connectivity Tests
 v0.8.0 (DHCP IPAM + VLAN Service Discovery)
=============================================

1. Pod Status
  [PASS] postgres is Running
  [PASS] hello-world is Running
  [PASS] no-hello-world is Running

2. Webhook Annotation Injection
  [PASS] postgres has Multus annotation
  [PASS] hello-world has Multus annotation
  [PASS] no-hello-world has Multus annotation

3. DHCP-Assigned VLAN IPs
  [PASS] postgres VLAN IP: 172.16.20.x
  [PASS] hello-world VLAN IP: 172.16.10.x
  [PASS] no-hello-world VLAN IP: 172.16.30.x

...

=============================================
 Results: 16 passed, 0 failed
=============================================

 ALL TESTS PASSED — VLAN segmentation is working!
```

## Manual Testing

```bash
# Port-forward and test hello-world (VLAN 10 → VLAN 20: ALLOWED)
kubectl port-forward -n demo hello-world 8080:8080
curl http://localhost:8080/
# {"database": {"reachable": true}, "message": "Hello from VLAN 10!..."}

# Port-forward and test no-hello-world (VLAN 30 → VLAN 20: BLOCKED)
kubectl port-forward -n demo no-hello-world 8082:8080
curl http://localhost:8082/
# {"database": {"reachable": false}, "message": "Cannot reach PostgreSQL on VLAN 20."}

# Check routing inside pods
kubectl exec hello-world -n demo -- ip route
# 172.16.0.0/12 via 172.16.10.1 dev net1 onlink   ← cross-VLAN goes through router

# DNS resolution
kubectl exec hello-world -n demo -- python3 -c \
  "import socket; print(socket.getaddrinfo('postgres-vlan.demo.svc.cluster.local', 5432))"
```

## Cleanup

```bash
kubectl delete -f example/04-apps.yaml
kubectl delete -f example/01-policy.yaml
kubectl delete -f example/00-vlans.yaml
kubectl delete namespace demo
```
