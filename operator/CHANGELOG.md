# Changelog

All notable changes to the cisco-restconf-operator are documented in this file.

**Current version: v0.8.1**

## Build & Deploy

```bash
# Build, test, and push (uses scripts/build-push.sh):
./scripts/build-push.sh v0.8.1

# Deploy:
helm upgrade cisco-restconf-operator ./charts/cisco-restconf-operator \
  --set image.tag=v0.8.1 \
  --set router.username=admin \
  --set router.password=1234
```

---

## [v0.8.1] - 2026-02-24

### Fixed
- **vlan-route CNI plugin**: Added `dev <ifname>` and `onlink` flags to `ip route add`.
  After `sbr` moves the VLAN subnet route to table 100, the gateway appears unreachable
  from the main routing table. The `onlink` flag tells the kernel the gateway is directly
  attached to the link, and `dev net1` specifies the correct interface.
  Without this fix, cross-VLAN traffic bypassed the router ACLs via Flannel.
- **CNI plugins image pull policy**: Changed from `IfNotPresent` to `Always` to ensure
  nodes pull the latest binary when the same tag is reused.

## [v0.8.0] - 2026-02-24

### Added
- **DHCP IPAM**: Pods now get IPs directly from the router's DHCP server instead of
  host-local static ranges. NADs use a `macvlan + dhcp + sbr + vlan-route` CNI plugin chain.
  - `dhcp` IPAM plugin requests IPs from the router's DHCP pool (range .100-.200).
  - `sbr` (source-based routing) plugin moves the DHCP default route to table 100,
    preserving Flannel's default route for cluster traffic.
  - `vlan-route` (custom CNI plugin) adds `172.16.0.0/12 via <gateway> dev net1 onlink`
    to the main routing table, ensuring cross-VLAN traffic goes through the router
    where ACLs are enforced.
- **vlan-route CNI plugin**: Custom Go binary (`cmd/vlan-route/main.go`) compiled into
  `Dockerfile.cni-plugins`. Runs after `sbr` in the CNI chain. Uses `onlink` flag because
  `sbr` moves the subnet route to table 100, making the gateway appear unreachable.
- **CNI plugins image**: New `Dockerfile.cni-plugins` multi-stage build that compiles
  `vlan-route` from Go and downloads `dhcp` from upstream CNI plugins v1.6.2.
- **DHCP CNI daemon**: DaemonSet now includes an init container that installs `dhcp` and
  `vlan-route` binaries to `/opt/cni/bin/` and a sidecar container that runs the DHCP daemon.
- **DHCP excluded-address**: Operator creates DHCP excluded-address on the router to
  prevent the gateway IP (.1) from being assigned to pods via DHCP.
- **VLAN Service Discovery**: New `cisco.io/vlan-service: "true"` annotation on pods
  triggers creation of a headless Service (`<pod-name>-vlan`) with Endpoints pointing
  to the pod's DHCP-assigned VLAN IP. Apps can use DNS instead of hardcoded IPs.
  - Example: postgres gets `postgres-vlan.demo.svc.cluster.local` resolving to its VLAN IP.
- **RESTCONF method**: `CreateDHCPExcludedAddress()` in `client.go`.
- **Documentation**: Added `docs/architecture.md` and `docs/troubleshooting.md`.
  Rewrote `README.md` and `example/README.md`.

### Changed
- **NADManager**: Removed `cidr` parameter from `CreateOrUpdate()`. Removed
  `calculateIPRange()` function. NAD config now uses plugin chain format with
  DHCP + sbr + vlan-route.
- **Example apps**: `hello-world` and `no-hello-world` now use DNS
  (`postgres-vlan.demo.svc.cluster.local`) instead of hardcoded IP `172.16.20.10`.
- **test-connectivity.sh**: Added tests for DHCP IPs, VLAN Service/Endpoints, and DNS
  resolution. Uses dynamic IPs from network-status instead of hardcoded addresses.
- **build-push.sh**: Now builds and pushes both the operator image and the CNI plugins image.
- **Test performance**: Changed test router host from unreachable `192.0.2.1` to
  `127.0.0.1:44399` (connection refused instantly). Tests: 188s -> 8.6s.

### Removed
- `calculateIPRange()` function from NADManager (no longer needed with DHCP IPAM).
- host-local IPAM configuration from NADs.

## [v0.7.0] - 2026-02-23

### Added
- **Full VLAN Automation**: Operator now handles all infrastructure setup automatically.
  User workflow reduced from 5 files to 3: `00-vlans.yaml`, `01-policy.yaml`, `04-apps.yaml`.
- **NADManager**: CiscoVLAN controller auto-creates NetworkAttachmentDefinitions (macvlan +
  host-local IPAM) in the operator namespace when a VLAN reaches Active state. Eliminates
  manual `03-network-attachments.yaml`.
- **VLAN Node Setup DaemonSet**: Helm chart deploys a DaemonSet that reads a ConfigMap
  (`cisco-vlan-interfaces`) and creates VLAN sub-interfaces on all nodes automatically.
  Eliminates manual `02-node-vlan-setup.yaml`.
- **Mutating Webhook**: Pods with `cisco.io/vlan` annotation automatically get
  `k8s.v1.cni.cncf.io/networks` injected by a mutating webhook. Validates that the
  referenced CiscoVLAN exists and is Active. Pods no longer need dual annotations.
- **PodReconciler**: Full implementation of `activePods` tracking — counts running pods
  per VLAN and updates `CiscoVLAN.status.activePods` in real time.
- **`ip nat inside`**: VLAN subinterfaces now include `ip nat inside` configuration,
  allowing pods on VLANs to reach external networks through the router.
- **`nodeTrunkInterface`**: New field on `CiscoRouterConfig.spec.router` to specify the
  trunk NIC name on cluster nodes (default: `enp2s0`).
- **ConfigMap integration**: Operator maintains `cisco-vlan-interfaces` ConfigMap with
  active VLAN IDs and trunk interface name for the DaemonSet.
- **Webhook TLS**: Helm chart auto-generates CA and signed certificates for the webhook.
- **RBAC**: Added ConfigMaps permissions for the operator service account.

### Changed
- **Example simplified**: Removed `02-node-vlan-setup.yaml` and `03-network-attachments.yaml`.
  Pods in `04-apps.yaml` only need `cisco.io/vlan` annotation.
- **CiscoVLANReconciler**: Now accepts `NADManager` for automatic NAD lifecycle management.

### Removed
- `example/02-node-vlan-setup.yaml` — replaced by Helm DaemonSet
- `example/03-network-attachments.yaml` — replaced by NADManager

## [v0.6.0] - 2026-02-23

### Added
- **End-to-end example demo** (`example/`): Full walkthrough demonstrating VLAN
  segmentation with real applications — Flask hello-world + PostgreSQL.
  - `hello-world/` — Flask app (port 8080) that connects to PostgreSQL across VLANs,
    with `/`, `/db`, and `/health` endpoints. Includes Dockerfile for linux/amd64.
  - `00-vlans.yaml` — 3 CiscoVLAN CRs: VLAN 10 (app), VLAN 20 (db), VLAN 30 (blocked).
  - `01-policy.yaml` — VLANPolicy allowing VLAN 10 → VLAN 20 on TCP 5432.
  - `02-node-vlan-setup.yaml` — DaemonSet to create VLAN sub-interfaces on nodes.
  - `03-network-attachments.yaml` — Multus NADs with macvlan + host-local IPAM.
  - `04-apps.yaml` — PostgreSQL, hello-world, and no-hello-world pods.
  - `test-connectivity.sh` — Automated test script verifying allowed and blocked traffic.
  - `README.md` — Step-by-step walkthrough with architecture diagram.

## [v0.5.1] - 2026-02-23

### Fixed
- **Docker image architecture**: v0.5.0 was built for arm64 (local Mac), causing
  `exec format error` on the amd64 cluster nodes. v0.5.1 is the same code rebuilt
  with `--platform linux/amd64`.

### Verified
- All 3 CiscoVLAN CRs created successfully with base ACLs on the real router.
- VLANPolicy CR (backend-to-db: vlan-10 -> vlan-20, TCP 5432/6379) applied correctly:
  - VLAN10_ACL: permit tcp rules inserted before deny rules.
  - VLAN20_ACL: established return rule inserted at the top.
- VLANPolicy deletion correctly reverts both ACLs to base state.
- VLAN deletion removes ACL from router and updates other VLANs' ACLs.
- Full lifecycle tested: create VLANs -> create policy -> delete policy -> delete VLANs.

## [v0.5.0] - 2026-02-23

### Added
- **ACL base per VLAN**: CiscoVLAN controller now creates an extended named ACL
  (e.g. `VLAN10_ACL`) when a VLAN is created. The ACL permits intra-VLAN traffic,
  denies traffic to other active VLANs, and permits everything else (internet).
- **ACL applied to subinterface**: `ip access-group <ACL> in` is applied to the
  GigabitEthernet subinterface automatically.
- **VLANPolicy controller (full implementation)**: Translates VLANPolicy CRs into
  ACL permit rules on the source VLAN and established return rules on the destination VLAN.
  Uses finalizer for cleanup on deletion.
- **ACL rebuild strategy**: Full ACL replacement via PUT on every change (idempotent).
- **RESTCONF client methods**: `CreateACL`, `DeleteACL`, `ApplyACLToInterface`,
  `RemoveACLFromInterface` in `internal/cisco/client.go`.
- **ACL builder**: `BuildACLForVLAN` shared function in `internal/controller/acl_builder.go`.
- **`SubnetToWildcard` helper**: Converts subnet masks to wildcard masks for ACL syntax.
- **Comprehensive unit tests**: Tests for all three controllers (CiscoRouterConfig,
  CiscoVLAN, VLANPolicy), ACL builder, RESTCONF client ACL methods, and models.

### Fixed
- **YANG field names corrected** (verified against IOS-XE 16.12 router):
  - Source: `ipv4-address` + `mask` (not `ipv4-address-prefix`)
  - Dest: `dest-ipv4-address` + `dest-mask` (not `dest-ipv4-address-prefix`)
  - Any: `any: [null]` / `dst-any: [null]` (YANG empty type)
  - Established: `established: [null]`
  - Sequence: string type (not int)

### Known Issue
- Image built without `--platform linux/amd64` causes exec format error. Fixed in v0.5.1.

## [v0.4.x] - 2026-02-23 (previous session)

### Notes
- Versions v0.4.0 through v0.4.4 were development iterations during YANG field
  name discovery and debugging. These versions contained partially working ACL
  implementations with incorrect YANG field names.

## [v0.3.x] - 2026-02-23 (previous session)

### Notes
- Versions v0.3.0 through v0.3.3 were iterations adding initial ACL support.
  ACL creation failed due to incorrect YANG model field names discovered during
  testing against the real router.

## [v0.2.1] - 2026-02-23 (previous session)

### Fixed
- Docker image caching issue on cluster nodes. Re-tagged from v0.2.0 to force pull.

## [v0.2.0] - 2026-02-23 (previous session)

### Added
- Initial ACL implementation attempt (before YANG corrections).

## [v0.1.0] - 2026-02-23 (initial)

### Added
- CiscoRouterConfig controller: validates router connectivity via RESTCONF.
- CiscoVLAN controller: creates/deletes dot1Q subinterfaces and DHCP pools.
- VLANPolicy controller: stub implementation (no-op).
- Helm chart with CRDs for CiscoRouterConfig, CiscoVLAN, VLANPolicy.
- Docker multi-stage build with distroless runtime.
