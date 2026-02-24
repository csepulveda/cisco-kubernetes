# Cisco RESTCONF Kubernetes Operator

A Kubernetes operator that provides declarative VLAN-level network segmentation between pods by integrating a K3s cluster with Cisco router infrastructure via RESTCONF.

Pods declare which VLAN they belong to with a single annotation. The operator handles everything else: router subinterfaces, DHCP pools, ACLs, CNI configuration, and DNS-based service discovery.

## How It Works

```
┌─────────────────────────────────────────────────────────────────────┐
│  K3s Cluster (3 nodes)                                              │
│                                                                     │
│  ┌──────────────┐    ┌──────────────┐    ┌───────────────┐         │
│  │ hello-world  │    │  PostgreSQL  │    │ no-hello-world│         │
│  │  (Flask)     │    │   (pg:16)    │    │  (Flask)      │         │
│  │  VLAN 10     │    │  VLAN 20     │    │  VLAN 30      │         │
│  │ 172.16.10.x  │    │ 172.16.20.x  │    │ 172.16.30.x   │         │
│  └──────┬───────┘    └──────┬───────┘    └──────┬────────┘         │
│         │ macvlan           │ macvlan           │ macvlan           │
│         │ enp2s0.10         │ enp2s0.20         │ enp2s0.30         │
└─────────┼───────────────────┼───────────────────┼──────────────────┘
          └─────────┬─────────┴─────────┬─────────┘
                    │  802.1Q trunk     │
             ┌──────┴───────────────────┴────────┐
             │  Cisco 4331 Router (RESTCONF)      │
             │                                    │
             │  GigabitEthernet0/0/0.10  (ACL)    │
             │  GigabitEthernet0/0/0.20  (ACL)    │
             │  GigabitEthernet0/0/0.30  (ACL)    │
             │                                    │
             │  VLAN10_ACL: permit tcp → 20:5432  │
             │  VLAN30_ACL: deny → 10, 20         │
             └────────────────────────────────────┘

Result:
  hello-world (VLAN 10) → PostgreSQL (VLAN 20)  ✅ ALLOWED
  no-hello-world (VLAN 30) → PostgreSQL (VLAN 20)  ❌ BLOCKED
```

Each pod gets two network interfaces:
- **eth0** — Flannel overlay (10.42.x.x) for Kubernetes internal traffic (API, DNS, Services)
- **net1** — VLAN via macvlan (172.16.x.x) for application data traffic, with DHCP from the router

Cross-VLAN traffic goes through the Cisco router where ACLs enforce segmentation.

## Features

- **Declarative VLANs** — `CiscoVLAN` CRD creates router subinterfaces, DHCP pools, ACLs, NADs, and node interfaces automatically
- **Policy-based segmentation** — `VLANPolicy` CRD translates high-level rules into router ACL entries
- **DHCP IPAM** — Pods get IPs from the router's DHCP server via a `macvlan + dhcp + sbr + vlan-route` CNI plugin chain
- **VLAN Service Discovery** — `cisco.io/vlan-service: "true"` annotation creates a headless Service with the pod's VLAN IP for DNS resolution
- **Mutating Webhook** — Pods only need `cisco.io/vlan: <vlan-name>` — the webhook injects all Multus config
- **Automatic node setup** — DaemonSet creates VLAN sub-interfaces and runs the DHCP CNI daemon on all nodes
- **Finalizer-based cleanup** — Deleting CRDs removes all associated router config
- **NAT** — Subinterfaces have `ip nat inside` for external network access

## Prerequisites

- K3s cluster (or Kubernetes with Flannel CNI)
- [Multus CNI](https://github.com/k8snetworkplumbingwg/multus-cni) installed
- Cisco IOS-XE router with RESTCONF enabled (tested on 4331 / IOS-XE 16.12)
- 802.1Q trunk between the switch and cluster nodes (NIC2)
- Private container registry (or modify image references)

## Quick Start

```bash
# 1. Build and push the operator + CNI plugins
cd operator/
./scripts/build-push.sh v0.8.0

# 2. Deploy with Helm
helm upgrade --install cisco-restconf-operator ./charts/cisco-restconf-operator \
  --set image.tag=v0.8.0 \
  --set router.username=admin \
  --set router.password='<password>'

# 3. Create VLANs (operator configures the router automatically)
kubectl apply -f example/00-vlans.yaml
kubectl get ciscovlans -w   # Wait for Active state

# 4. Create network policies
kubectl apply -f example/01-policy.yaml

# 5. Deploy applications
kubectl apply -f example/04-apps.yaml

# 6. Verify
bash example/test-connectivity.sh
```

## CRDs

### CiscoVLAN

Defines a VLAN. The operator creates the router subinterface, DHCP pool, ACL, NAD, and node interfaces.

```yaml
apiVersion: cisco.io/v1alpha1
kind: CiscoVLAN
metadata:
  name: vlan-20
spec:
  vlanId: 20
  cidr: "172.16.20.0/24"
  gateway: "172.16.20.1"
  dhcpRange:
    start: "172.16.20.100"
    end: "172.16.20.200"
```

Status: `Pending` → `Configuring` → `Active` → `Deleting`

### VLANPolicy

Defines inter-VLAN access rules. Generates permit ACL entries on the source VLAN and established return entries on the destination.

```yaml
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: app-to-db
spec:
  source: vlan-10
  destination: vlan-20
  rules:
    - protocol: tcp
      ports: [5432]
```

### CiscoRouterConfig

Singleton that configures the router connection. Created automatically by the Helm chart.

```yaml
apiVersion: cisco.io/v1alpha1
kind: CiscoRouterConfig
metadata:
  name: cisco-router
spec:
  router:
    host: "192.168.200.1"
    port: 443
    credentialsSecret:
      name: cisco-router-credentials
      namespace: cisco-operator-system
    trunkInterface: "GigabitEthernet0/0/0"
    nodeTrunkInterface: "enp2s0"
```

## Pod Annotations

| Annotation | Description |
|-----------|-------------|
| `cisco.io/vlan: <vlan-name>` | Assigns pod to a VLAN. The mutating webhook injects the Multus annotation. |
| `cisco.io/vlan-service: "true"` | Creates a headless Service `<pod-name>-vlan` pointing to the DHCP-assigned VLAN IP. |

Example pod:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: my-app
  annotations:
    cisco.io/vlan: vlan-10
    cisco.io/vlan-service: "true"
spec:
  containers:
    - name: my-app
      image: my-app:latest
```

Other pods can reach it via DNS: `my-app-vlan.<namespace>.svc.cluster.local`

## CNI Plugin Chain

Each VLAN NAD uses a four-plugin CNI chain:

```
macvlan → dhcp → sbr → vlan-route
```

| Plugin | Role |
|--------|------|
| **macvlan** | Creates net1 interface on the node's VLAN sub-interface (e.g., `enp2s0.20`) |
| **dhcp** | Requests an IP from the router's DHCP server |
| **sbr** | Moves the DHCP default route to table 100 (source-based routing), preserving Flannel's default route |
| **vlan-route** | Adds `172.16.0.0/12 via <gateway> dev net1 onlink` to the main table, ensuring cross-VLAN traffic goes through the router |

Resulting routing in each pod:

```
Main table:   default via 10.42.x.1 dev eth0          (Flannel)
              172.16.0.0/12 via 172.16.X.1 dev net1    (VLANs → router → ACL)
Table 100:    default via 172.16.X.1 dev net1           (source-based, from sbr)
Rule:         from 172.16.X.Y lookup 100
```

## Project Structure

```
operator/
├── api/v1alpha1/                           # CRD type definitions
├── cmd/
│   ├── main.go                             # Operator entrypoint
│   └── vlan-route/main.go                  # Custom CNI plugin
├── internal/
│   ├── controller/
│   │   ├── ciscovlan_controller.go         # VLAN lifecycle + NAD + ConfigMap
│   │   ├── vlanpolicy_controller.go        # ACL rule management
│   │   ├── ciscorouterconfig_controller.go # Router health checks
│   │   ├── pod_controller.go               # activePods + VLAN Service/Endpoints
│   │   └── acl_builder.go                  # ACL generation logic
│   ├── cisco/
│   │   ├── client.go                       # RESTCONF HTTP client
│   │   └── models.go                       # IOS-XE YANG model structs
│   ├── network/
│   │   └── nad_manager.go                  # NAD CRUD (macvlan+dhcp+sbr+vlan-route)
│   └── webhook/
│       └── pod_webhook.go                  # Mutating webhook
├── charts/cisco-restconf-operator/         # Helm chart
│   └── templates/
│       ├── deployment.yaml                 # Operator Deployment
│       ├── webhook.yaml                    # Webhook TLS + config
│       └── vlan-node-setup.yaml            # DaemonSet + DHCP daemon
├── example/                                # End-to-end demo
├── scripts/                                # build-push.sh, test.sh
├── Dockerfile                              # Operator image
├── Dockerfile.cni-plugins                  # dhcp + vlan-route image
└── docs/                                   # Documentation
    ├── architecture.md                     # Detailed architecture
    └── troubleshooting.md                  # Common issues and fixes
```

## Build & Deploy

```bash
# Run tests
./scripts/test.sh

# Build and push operator + CNI plugins images
./scripts/build-push.sh v0.8.0

# Deploy/upgrade
helm upgrade --install cisco-restconf-operator ./charts/cisco-restconf-operator \
  --set image.tag=v0.8.0 \
  --set router.username=admin \
  --set router.password='<password>'

# Build the example Flask app
docker build --platform linux/amd64 -t 192.168.100.254:5000/hello-world:v1 example/hello-world/
docker push 192.168.100.254:5000/hello-world:v1
```

## Documentation

- [Architecture](docs/architecture.md) — Detailed system design, CNI chain, routing, and ACL logic
- [Troubleshooting](docs/troubleshooting.md) — Common issues and debugging steps
- [Example Demo](example/README.md) — Step-by-step walkthrough with Flask + PostgreSQL
- [Changelog](CHANGELOG.md) — Version history

## License

Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
