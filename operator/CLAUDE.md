# Cisco Kubernetes VLAN Operator

## Project Overview

Go-based Kubernetes operator that integrates a K3s cluster with Cisco network infrastructure (Router 4331 + Catalyst Switch) to provide declarative VLAN-level network isolation between pods using CRDs and RESTCONF.

**Current version: v0.8.1**

## Physical Infrastructure

| Component | Model | IP | Role |
|-----------|-------|-----|------|
| Router | Cisco 4331 (IOS-XE 16.12) | 192.168.200.1 (LAN) / 192.168.100.254 (WAN) | Gateway, DHCP, ACLs, NAT, RESTCONF |
| Switch | Catalyst | 192.168.200.2 | L2 switching, VLAN trunks |
| Node 1 | Mini PC (8 vCPU, 32 GB) | 192.168.200.11 | K3s server+worker |
| Node 2 | Mini PC (8 vCPU, 24 GB) | 192.168.200.12 | K3s server+worker |
| Node 3 | Mini PC (4 vCPU, 16 GB) | 192.168.200.13 | K3s server+worker |

**NICs per node:** NIC1 (`enp1s0`) = management VLAN 1, NIC2 (`enp2s0`) = trunk for app VLANs

**Networks:**
- Management: 192.168.200.0/24 (VLAN 1)
- Application VLANs: 172.16.0.0/12 (auto-configured per CRD)
- External/WAN: 192.168.100.0/24

**SSH Access (port-forwards via router WAN):**
- Node 1: `ssh -p 2201 192.168.100.254`
- Node 2: `ssh -p 2202 192.168.100.254`
- Node 3: `ssh -p 2203 192.168.100.254`
- K8s API: `192.168.100.254:6443`
- Switch telnet: `192.168.100.254:2300`

## Technology Stack

- **Language:** Go 1.24+ with Kubebuilder v4
- **Kubernetes:** K3s (3-node HA with embedded etcd)
- **CNI:** Flannel (pod overlay 10.42.0.0/16) + Multus + macvlan + DHCP + sbr + vlan-route (VLAN data plane)
- **Router API:** RESTCONF over HTTPS (self-signed cert, basic auth)
- **Container:** Multi-stage build, distroless runtime
- **Registry:** Private at 192.168.100.254:5000
- **Deploy:** Helm chart

## Architecture

Dual network planes per pod:
- `eth0`: Flannel overlay (10.42.x.x) — K8s internal (API, DNS, services)
- `net1`: VLAN via macvlan on NIC2 trunk (172.16.x.x) — app-to-app data traffic

CNI plugin chain: `macvlan → dhcp → sbr → vlan-route`
- `macvlan` creates net1 on the VLAN sub-interface
- `dhcp` gets IP from router's DHCP server (range .100-.200)
- `sbr` moves DHCP default route to table 100 (source-based routing), preserving Flannel's default route
- `vlan-route` adds `172.16.0.0/12 via <gateway> dev net1 onlink` to main table for cross-VLAN routing through the router

Router-on-a-stick: all inter-VLAN traffic passes through router where ACLs enforce segmentation.

VLAN Service Discovery: Pods with `cisco.io/vlan-service: "true"` get a headless Service
(`<pod-name>-vlan`) with Endpoints pointing to their DHCP-assigned VLAN IP. Other pods
use DNS (`postgres-vlan.demo.svc.cluster.local`) instead of hardcoded IPs.

## CRDs (API group: `cisco.io/v1alpha1`)

### CiscoRouterConfig (Singleton, Cluster-scoped)
Router connection config. Spec: `router.host`, `router.port`, `router.credentialsSecret`, `router.trunkInterface`, `router.nodeTrunkInterface`, `reconciliation.*`, `vlanDefaults.*`

### CiscoVLAN (Cluster-scoped, shortName: `cvlan`)
Defines a VLAN. Spec: `vlanId` (2-4094), `cidr` (must be in 172.16.0.0/12), `gateway`, `dhcpRange.start/end`.
Status: Pending -> Configuring -> Active -> Deleting. Finalizer: `cisco.io/vlan-protection`.
On create: subinterface (with NAT inside) + DHCP pool + DHCP excluded-address + base ACL + ACL applied + NAD (DHCP+sbr+vlan-route) + ConfigMap update.

### VLANPolicy (Cluster-scoped, shortName: `vpol`)
Inter-VLAN access rules. Spec: `source`, `destination` (CiscoVLAN names), `rules[].protocol` (tcp/udp/icmp), `rules[].ports`.
Status: Pending -> Applied. Generates permit ACL entries on source + established return on destination.

## Project Structure

```
operator/
├── api/v1alpha1/              # CRD type definitions (Go structs)
├── cmd/
│   ├── main.go                # controller-runtime manager + webhook registration
│   └── vlan-route/main.go     # Custom CNI plugin (cross-VLAN routing)
├── internal/
│   ├── controller/
│   │   ├── ciscovlan_controller.go       # FULLY IMPLEMENTED — VLAN lifecycle + NAD + ConfigMap + DHCP excluded-address
│   │   ├── vlanpolicy_controller.go      # FULLY IMPLEMENTED — ACL rules
│   │   ├── ciscorouterconfig_controller.go # FULLY IMPLEMENTED — router health
│   │   ├── pod_controller.go             # FULLY IMPLEMENTED — activePods + VLAN Service/Endpoints
│   │   ├── acl_builder.go                # FULLY IMPLEMENTED — ACL generation
│   │   └── *_test.go
│   ├── cisco/
│   │   ├── client.go           # RESTCONF HTTP client (subinterface+NAT, DHCP, DHCP excluded-address, ACL CRUD)
│   │   └── models.go           # JSON data structures for IOS-XE YANG models
│   ├── network/
│   │   ├── nad_manager.go      # FULLY IMPLEMENTED — NAD CRUD (macvlan + DHCP + sbr + vlan-route plugin chain)
│   │   └── nad_manager_test.go
│   └── webhook/
│       ├── pod_webhook.go      # FULLY IMPLEMENTED — mutating webhook
│       └── pod_webhook_test.go
├── charts/cisco-restconf-operator/  # Helm chart
│   └── templates/
│       ├── deployment.yaml     # Operator + webhook TLS mount
│       ├── webhook.yaml        # TLS Secret + Service + MutatingWebhookConfiguration
│       ├── vlan-node-setup.yaml # DaemonSet + ConfigMap + DHCP daemon sidecar + CNI plugins init
│       └── ...
├── config/crd/bases/           # Generated CRD YAML
├── config/samples/             # Sample CRs
├── example/                    # v0.8.0 end-to-end demo (3 files: VLANs, Policy, Apps)
├── scripts/                    # build-push.sh, test.sh
├── docs/                       # Documentation
│   ├── architecture.md         # Detailed system design
│   └── troubleshooting.md      # Common issues and fixes
├── CHANGELOG.md
├── Dockerfile                  # Operator image
└── Dockerfile.cni-plugins      # dhcp + vlan-route CNI plugins image
```

## What Works Today (v0.8.0)

- CiscoVLAN: creates subinterface (with `ip nat inside`) + DHCP pool + DHCP excluded-address + base ACL on router via RESTCONF
- VLANPolicy: translates policy rules to ACL permit/deny entries on both VLANs
- CiscoRouterConfig: validates router connectivity, reports hostname/version
- Finalizer-based cleanup on deletion (VLAN, policy)
- Idempotent ACL rebuild via PUT (full replacement)
- **DHCP IPAM** — Pods get IPs from router's DHCP server (not host-local static ranges)
- **CNI plugin chain** — macvlan + dhcp + sbr + vlan-route ensures correct routing
- **vlan-route plugin** — Custom CNI plugin adds 172.16.0.0/12 route through VLAN gateway with `onlink` flag
- **DHCP daemon** — DaemonSet runs DHCP CNI daemon on all nodes (installed via init container)
- **Auto-create NADs** — NADManager creates macvlan + DHCP + sbr + vlan-route NetworkAttachmentDefinitions
- **Auto-create VLAN interfaces on nodes** — DaemonSet reads ConfigMap and creates interfaces
- **Mutating webhook** — injects `k8s.v1.cni.cncf.io/networks` annotation into pods with `cisco.io/vlan`
- **activePods tracking** — PodReconciler counts running pods per VLAN
- **VLAN Service Discovery** — `cisco.io/vlan-service` annotation creates headless Service + Endpoints for VLAN IP
- **NAT inside** — VLAN subinterfaces have `ip nat inside` for external network access
- **ACL enforcement verified** — hello-world (VLAN 10) reaches postgres (VLAN 20); no-hello-world (VLAN 30) is blocked
- End-to-end demo: 3 files only (VLANs, Policy, Apps)
- Unit tests for all controllers, ACL builder, RESTCONF client, NADManager, webhook
- Helm chart with leader election, webhook TLS, DaemonSet + DHCP daemon + CNI plugins

## Pod Annotations

| Annotation | Description |
|-----------|-------------|
| `cisco.io/vlan: <vlan-name>` | Assigns pod to a VLAN (webhook injects Multus annotation) |
| `cisco.io/vlan-service: "true"` | Creates headless Service `<pod-name>-vlan` with VLAN IP |

## User Workflow (v0.8.0)

```bash
kubectl apply -f 00-vlans.yaml    # Operator creates everything: router config + NADs + node interfaces
kubectl apply -f 01-policy.yaml   # Operator configures ACLs
kubectl apply -f 04-apps.yaml     # Pods only need cisco.io/vlan annotation; use DNS for cross-VLAN
```

## Build & Deploy

```bash
# Run tests
./scripts/test.sh

# Build and push operator + CNI plugins images
./scripts/build-push.sh v0.8.1

# Deploy operator
helm upgrade cisco-restconf-operator ./charts/cisco-restconf-operator \
  --set image.tag=v0.8.1 \
  --set router.username=admin \
  --set router.password=1234

# Build example app (from operator/ dir)
docker build --platform linux/amd64 -t 192.168.100.254:5000/hello-world:v1 example/hello-world/
docker push 192.168.100.254:5000/hello-world:v1
```

## RESTCONF Endpoints Used

Base: `https://192.168.200.1:443/restconf`

| Operation | Method | Path |
|-----------|--------|------|
| Router info | GET | `/data/Cisco-IOS-XE-native:native/hostname` |
| Subinterface | PUT/DELETE | `/data/ietf-interfaces:interfaces/interface={name}.{vid}` |
| DHCP pool | PUT/DELETE | `/data/Cisco-IOS-XE-native:native/ip/dhcp/pool={name}` |
| DHCP excluded-address | PUT | `/data/Cisco-IOS-XE-native:native/ip/dhcp/excluded-address={addr}` |
| ACL | PUT/DELETE | `/data/Cisco-IOS-XE-acl:native/ip/access-list/extended={name}` |
| ACL binding | PUT/DELETE | on subinterface config |

## Key YANG Quirks (IOS-XE 16.12)

- Source IP: `ipv4-address` + `mask` (NOT `ipv4-address-prefix`)
- Dest IP: `dest-ipv4-address` + `dest-mask`
- Any: `any: [null]` / `dst-any: [null]` (YANG empty type)
- Established: `established: [null]`
- ACL sequence numbers: string type (not int)
- NAT inside: `Cisco-IOS-XE-nat:nat` -> `inside: [null]` (YANG empty leaf)

## Version History

- **v0.8.1** — Fixed vlan-route CNI plugin (onlink flag), Always pull policy for CNI image
- **v0.8.0** — DHCP IPAM + vlan-route CNI plugin + VLAN Service Discovery
- **v0.7.0** — Full VLAN automation: NADManager, DaemonSet, mutating webhook, PodReconciler, NAT inside
- **v0.6.0** — End-to-end example demo (Flask + PostgreSQL VLAN segmentation)
- **v0.5.1** — Docker image rebuilt for linux/amd64
- **v0.5.0** — Full ACL implementation + VLANPolicy controller + YANG corrections
- **v0.4.x** — YANG field name debugging iterations
- **v0.3.x** — Initial ACL support (broken)
- **v0.2.x** — First ACL attempt
- **v0.1.0** — Core VLAN + DHCP + CiscoRouterConfig
