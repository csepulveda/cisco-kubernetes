# Architecture

## Overview

The Cisco RESTCONF Kubernetes Operator bridges Kubernetes pod networking with Cisco router infrastructure. It uses Custom Resource Definitions (CRDs) to provide a declarative API for VLAN management and inter-VLAN access control, automating all router configuration via RESTCONF.

## Physical Infrastructure

```
                  ┌────────────────────────┐
                  │  WAN (192.168.100.0/24)│
                  └───────────┬────────────┘
                              │
                  ┌───────────┴────────────┐
                  │   Cisco 4331 Router    │
                  │   IOS-XE 16.12         │
                  │                        │
                  │   Gi0/0/0 (trunk)      │──── RESTCONF API (443)
                  │     .10  .20  .30      │
                  │                        │
                  │   DHCP server per VLAN │
                  │   ACLs per subinterface│
                  │   NAT (ip nat inside)  │
                  └───────────┬────────────┘
                              │ 802.1Q trunk
                  ┌───────────┴────────────┐
                  │   Catalyst Switch      │
                  │   VLAN trunks to nodes │
                  └──┬────────┬────────┬───┘
                     │        │        │
               ┌─────┴──┐ ┌──┴─────┐ ┌┴───────┐
               │ Node 1 │ │ Node 2 │ │ Node 3 │
               │ NIC1   │ │ NIC1   │ │ NIC1   │  ← Management (enp1s0)
               │ NIC2   │ │ NIC2   │ │ NIC2   │  ← VLAN trunk (enp2s0)
               └────────┘ └────────┘ └────────┘
```

Each node has two NICs:
- **NIC1 (enp1s0)** — Management network (192.168.200.0/24, VLAN 1)
- **NIC2 (enp2s0)** — Application VLAN trunk (802.1Q tagged)

## Dual Network Plane

Every pod with a VLAN annotation gets two network interfaces:

```
┌─────────────────────────────┐
│  Pod                        │
│                             │
│  eth0  (Flannel)            │  ← 10.42.x.x — K8s API, DNS, Services
│  net1  (macvlan on VLAN)    │  ← 172.16.x.x — Application data traffic
└─────────────────────────────┘
```

- **eth0**: Standard Kubernetes networking via Flannel overlay. Used for cluster-internal communication (API server, CoreDNS, Kubernetes Services).
- **net1**: Added by Multus using a macvlan interface on the node's VLAN sub-interface. Used for application-level data traffic that must traverse the router for ACL enforcement.

## CNI Plugin Chain

The NetworkAttachmentDefinition (NAD) for each VLAN configures a four-plugin CNI chain:

```
macvlan → dhcp → sbr → vlan-route
```

### 1. macvlan

Creates the `net1` interface as a macvlan sub-interface on the node's VLAN trunk (e.g., `enp2s0.20`). Uses bridge mode so pods on the same node and VLAN can communicate directly.

### 2. dhcp

Sends a DHCP request through `net1` to the Cisco router's DHCP server. The router assigns an IP from the configured pool (e.g., 172.16.20.100-200). The DHCP daemon runs as a sidecar in the DaemonSet on each node.

### 3. sbr (source-based routing)

The DHCP plugin sets a default route through the VLAN gateway, which would override Flannel's default route and break cluster networking. The `sbr` plugin fixes this by:

1. Removing the DHCP default route from the main routing table
2. Creating a new routing table (100) with the VLAN default route
3. Adding an `ip rule`: `from <vlan-ip> lookup 100`

This means: traffic **from** the VLAN IP uses table 100 (VLAN gateway), while all other traffic uses the main table (Flannel).

### 4. vlan-route (custom)

After `sbr` runs, cross-VLAN destinations (e.g., 172.16.20.x from a VLAN 10 pod) would use Flannel's default route, bypassing the router and its ACLs. The `vlan-route` plugin adds:

```
172.16.0.0/12 via <vlan-gateway> dev net1 onlink
```

This ensures all traffic destined for any VLAN subnet goes through the router where ACLs are enforced. The `onlink` flag is required because `sbr` moved the subnet route to table 100, making the gateway appear unreachable from the main table.

### Resulting Routing Table

```
# Main table (default)
default via 10.42.1.1 dev eth0                    # Flannel (K8s internal)
10.42.0.0/16 via 10.42.1.1 dev eth0               # Pod CIDR
10.42.1.0/24 dev eth0 proto kernel scope link      # Local subnet
172.16.0.0/12 via 172.16.10.1 dev net1 onlink      # All VLANs → router

# Table 100 (source-based, from sbr)
default via 172.16.10.1 dev net1                   # VLAN gateway
172.16.10.0/24 dev net1 proto kernel scope link    # VLAN subnet

# IP rules
from 172.16.10.5 lookup 100                       # Source-based routing
```

Traffic flow:
- **Pod → K8s Service/API/DNS**: eth0 → Flannel → stays in cluster
- **Pod → any 172.16.x.x**: net1 → VLAN gateway → router (ACL check) → destination VLAN
- **Pod (as VLAN IP) → internet**: table 100 → VLAN gateway → router NAT → internet

## Operator Controllers

### CiscoVLAN Controller

Manages the full VLAN lifecycle:

1. **Finalizer** — Adds `cisco.io/vlan-finalizer` for cleanup on deletion
2. **Router config** — Creates dot1Q subinterface with `ip nat inside` via RESTCONF
3. **DHCP pool** — Creates a DHCP pool on the router for the VLAN's address range
4. **DHCP excluded-address** — Excludes the gateway IP from DHCP assignments
5. **ACL** — Creates a base ACL (permit intra-VLAN, deny other VLANs, permit internet) and applies it to the subinterface
6. **NAD** — Creates a NetworkAttachmentDefinition with the macvlan+dhcp+sbr+vlan-route plugin chain
7. **ConfigMap** — Updates `cisco-vlan-interfaces` ConfigMap with active VLAN IDs for the DaemonSet
8. **Deletion** — Removes all of the above in reverse order

State machine: `Pending` → `Configuring` → `Active` → `Deleting`

### VLANPolicy Controller

Translates high-level policies into ACL entries:

- **Source VLAN ACL**: Adds permit entries (e.g., `permit tcp <src> <dst> eq 5432`)
- **Destination VLAN ACL**: Adds established return entries (e.g., `permit tcp <dst> <src> established`)
- Uses finalizer for cleanup — removes permit entries and rebuilds ACLs on deletion

### CiscoRouterConfig Controller

Validates router connectivity on creation/update:

1. Reads credentials from the referenced Secret
2. Sends a RESTCONF GET to fetch hostname and version
3. Updates status with connection result

### Pod Controller

Tracks active pods per VLAN and manages VLAN Service Discovery:

- **activePods**: Counts running pods per VLAN and updates `CiscoVLAN.status.activePods`
- **VLAN Service**: When a pod has `cisco.io/vlan-service: "true"`, creates a headless Service (`<pod-name>-vlan`) and Endpoints pointing to the pod's DHCP-assigned VLAN IP
- **Cleanup**: Deletes the Service and Endpoints when the pod is deleted

### Mutating Webhook

Intercepts pod creation and injects Multus configuration:

1. Checks for `cisco.io/vlan: <vlan-name>` annotation
2. Validates the referenced CiscoVLAN exists and is Active
3. Injects `k8s.v1.cni.cncf.io/networks: <namespace>/<vlan-name>-net` annotation

## DaemonSet Components

The Helm chart deploys a DaemonSet with three components:

### Init Container: install-cni-plugins

Uses the `cni-plugins` image to copy `dhcp` and `vlan-route` binaries to `/opt/cni/bin/` on each node.

### Container: vlan-setup

Runs a loop every 30 seconds reading the `cisco-vlan-interfaces` ConfigMap and creating VLAN sub-interfaces on the node's trunk NIC (e.g., `ip link add link enp2s0 name enp2s0.20 type vlan id 20`).

### Container: dhcp-daemon

Runs the CNI DHCP daemon (`/opt/cni/bin/dhcp daemon`) which listens on a Unix socket at `/run/cni/dhcp.sock`. When the DHCP CNI plugin is invoked during pod creation, it communicates with this daemon to perform DHCP transactions.

## ACL Structure

Each VLAN gets an ACL applied inbound on its subinterface. The ACL is built by `acl_builder.go`:

```
VLAN10_ACL:
  10 permit ip 172.16.10.0 0.0.0.255 172.16.10.0 0.0.0.255     # Intra-VLAN
  20 permit tcp 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255 eq 5432  # Policy: allow DB
  100 deny ip 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255       # Deny VLAN 20
  110 deny ip 172.16.10.0 0.0.0.255 172.16.30.0 0.0.0.255       # Deny VLAN 30
  200 permit ip any any                                           # Allow internet

VLAN20_ACL:
  10 permit ip 172.16.20.0 0.0.0.255 172.16.20.0 0.0.0.255     # Intra-VLAN
  20 permit tcp 172.16.20.0 0.0.0.255 172.16.10.0 0.0.0.255 established  # Return traffic
  100 deny ip 172.16.20.0 0.0.0.255 172.16.10.0 0.0.0.255       # Deny VLAN 10
  110 deny ip 172.16.20.0 0.0.0.255 172.16.30.0 0.0.0.255       # Deny VLAN 30
  200 permit ip any any                                           # Allow internet

VLAN30_ACL:
  10 permit ip 172.16.30.0 0.0.0.255 172.16.30.0 0.0.0.255     # Intra-VLAN
  100 deny ip 172.16.30.0 0.0.0.255 172.16.10.0 0.0.0.255       # Deny VLAN 10
  110 deny ip 172.16.30.0 0.0.0.255 172.16.20.0 0.0.0.255       # Deny VLAN 20
  200 permit ip any any                                           # Allow internet
```

Policy entries (sequence 20+) are inserted before deny entries (sequence 100+). ACLs are rebuilt entirely (PUT) on every change for idempotency.

## RESTCONF Integration

The operator communicates with the Cisco router via RESTCONF (RFC 8040) over HTTPS:

| Operation | Method | RESTCONF Path |
|-----------|--------|---------------|
| Router info | GET | `/data/Cisco-IOS-XE-native:native/hostname` |
| Subinterface | PUT/DELETE | `/data/ietf-interfaces:interfaces/interface={name}.{vid}` |
| DHCP pool | PUT/DELETE | `/data/Cisco-IOS-XE-native:native/ip/dhcp/pool={name}` |
| DHCP excluded-address | PUT | `/data/Cisco-IOS-XE-native:native/ip/dhcp/excluded-address={addr}` |
| ACL | PUT/DELETE | `/data/Cisco-IOS-XE-acl:native/ip/access-list/extended={name}` |
| ACL binding | PUT/DELETE | On subinterface config |

All operations use basic authentication with TLS (self-signed certificates accepted).
