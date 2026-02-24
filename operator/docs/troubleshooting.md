# Troubleshooting

## Pod has no net1 interface

**Symptoms:** Pod is running but only has `eth0`, no `net1`.

**Check webhook injection:**
```bash
kubectl get pod <pod> -n <ns> -o jsonpath='{.metadata.annotations.k8s\.v1\.cni\.cncf\.io/networks}'
```
If empty, the mutating webhook didn't inject the annotation. Verify:
- Pod has `cisco.io/vlan: <vlan-name>` annotation
- The referenced CiscoVLAN is in `Active` state: `kubectl get ciscovlans`
- Webhook is running: `kubectl get pods -n cisco-operator-system -l app=cisco-restconf-operator`

**Check Multus:**
```bash
kubectl describe pod <pod> -n <ns> | grep -A5 Events
```
Look for `AddedInterface` events from multus. If missing, check Multus logs:
```bash
kubectl logs -n kube-system -l app=multus --tail=50
```

## Pod has net1 but no VLAN IP

**Symptoms:** `net1` interface exists but has no IP address.

This usually means the DHCP transaction failed. Check:

1. **DHCP daemon running:**
```bash
kubectl get pods -n cisco-operator-system -l app=vlan-setup
kubectl logs -n cisco-operator-system <vlan-setup-pod> -c dhcp-daemon --tail=20
```

2. **DHCP socket exists:**
```bash
kubectl exec -n cisco-operator-system <vlan-setup-pod> -c dhcp-daemon -- ls -la /run/cni/dhcp.sock
```

3. **VLAN interface on node:**
```bash
kubectl exec -n cisco-operator-system <vlan-setup-pod> -c vlan-setup -- ip link show enp2s0.20
```

4. **DHCP pool on router:** Verify via router CLI or RESTCONF that the DHCP pool exists and has available addresses.

## dhcp.sock: bind: address already in use

The DHCP daemon sidecar failed to start because a stale socket exists.

This is handled automatically by the startup script (`rm -f /run/cni/dhcp.sock`). If it still occurs:

```bash
# Restart the DaemonSet pod on the affected node
kubectl delete pod <vlan-setup-pod> -n cisco-operator-system
```

## DHCP daemon: failed to Statfs netns

**Error:** `failed to Statfs "/var/run/netns/cni-xxx": no such file or directory`

The DHCP daemon can't access pod network namespaces. Verify the DaemonSet mounts `/var/run/netns` with `mountPropagation: HostToContainer`:

```bash
kubectl get ds -n cisco-operator-system -o yaml | grep -A3 netns
```

Expected:
```yaml
- name: netns
  mountPath: /var/run/netns
  mountPropagation: HostToContainer
```

## Cross-VLAN traffic not blocked (ACL bypass)

**Symptoms:** Pods on different VLANs can reach each other even without a VLANPolicy.

**Check the routing table inside the pod:**
```bash
kubectl exec <pod> -n <ns> -- ip route
```

You should see:
```
172.16.0.0/12 via 172.16.X.1 dev net1 onlink
```

If this route is **missing**, the `vlan-route` CNI plugin isn't working:

1. **Check binary exists on nodes:**
```bash
kubectl exec -n cisco-operator-system <vlan-setup-pod> -c dhcp-daemon -- ls -la /host-cni-bin/vlan-route
```

2. **Check Multus logs for errors:**
```bash
kubectl logs -n kube-system <multus-pod> --tail=50 | grep -i "vlan-route\|error"
```

Common error: `Nexthop has invalid gateway` — means the `onlink` flag is missing from the `vlan-route` binary. Rebuild and redeploy the CNI plugins image.

3. **Check NAD config includes vlan-route:**
```bash
kubectl get nad -n cisco-operator-system -o jsonpath='{.items[*].spec.config}' | python3 -m json.tool
```

The plugins array must include `{ "type": "vlan-route" }` after `{ "type": "sbr" }`.

4. **Force NAD update:** If NADs were created before the `vlan-route` code was added, the operator won't update them (VLANs are already Active). Either:
   - Delete and recreate the CiscoVLAN CRDs, or
   - Patch NADs manually:
   ```bash
   kubectl patch nad <vlan>-net -n cisco-operator-system --type=merge \
     -p '{"spec":{"config":"...updated config with vlan-route..."}}'
   ```

## CNI plugins image not updated on nodes

**Symptoms:** New CNI plugin binary isn't deployed despite pushing a new image.

The init container uses `imagePullPolicy: IfNotPresent`. If you push a new image with the same tag, nodes use the cached version.

**Fix:** Use a new tag for each build:
```bash
# In values.yaml, change the tag
cniPluginsImage:
  tag: "v0.8.2"   # Increment tag

# Redeploy
helm upgrade cisco-restconf-operator ./charts/cisco-restconf-operator ...
```

**Verify the image digest on nodes:**
```bash
kubectl get pods -n cisco-operator-system -l app=vlan-setup \
  -o jsonpath='{range .items[*]}{.metadata.name}: {.status.initContainerStatuses[0].imageID}{"\n"}{end}'
```

## CiscoVLAN stuck in Configuring/Error state

**Check status message:**
```bash
kubectl get ciscovlans
kubectl describe ciscovlan <name>
```

Common causes:
- **"No CiscoRouterConfig resource found"** — Create the CiscoRouterConfig CR (Helm chart does this automatically)
- **"Failed to read credentials secret"** — The Secret referenced by CiscoRouterConfig doesn't exist
- **"Failed to create subinterface"** — Router unreachable. Check `kubectl describe ciscorouterconfig`
- **"Failed to create DHCP pool"** — RESTCONF error. Check router logs.

**Check operator logs:**
```bash
kubectl logs -n cisco-operator-system -l app=cisco-restconf-operator --tail=50
```

## VLAN Service (postgres-vlan) not created

The Service is created by the PodReconciler when:
1. Pod has `cisco.io/vlan-service: "true"` annotation
2. Pod is in `Running` phase
3. Multus `k8s.v1.cni.cncf.io/network-status` annotation contains a VLAN IP

**Check annotations:**
```bash
kubectl get pod <pod> -n <ns> -o jsonpath='{.metadata.annotations}' | python3 -m json.tool
```

**Check operator logs for VLAN Service events:**
```bash
kubectl logs -n cisco-operator-system -l app=cisco-restconf-operator | grep -i "vlan.*service\|ensureVLAN"
```

## Tests running slowly (>30 seconds)

Unit tests use envtest (real etcd + kube-apiserver). If the router host in test fixtures is set to an unreachable IP (e.g., `192.0.2.1`), each RESTCONF call waits for a TCP timeout (~30s).

**Fix:** Use `127.0.0.1` with a closed port (e.g., `44399`) so connections are refused instantly instead of timing out.

## Useful commands

```bash
# Check all VLAN states
kubectl get ciscovlans -o wide

# Check all policies
kubectl get vlanpolicies -o wide

# Check NADs
kubectl get nad -A

# Check DaemonSet
kubectl get pods -n cisco-operator-system -l app=vlan-setup -o wide

# Check operator logs
kubectl logs -n cisco-operator-system -l app=cisco-restconf-operator -f

# Check Multus logs on a specific node
kubectl logs -n kube-system <multus-pod> --tail=100

# Check pod routing
kubectl exec <pod> -n <ns> -- ip route
kubectl exec <pod> -n <ns> -- ip route show table 100
kubectl exec <pod> -n <ns> -- ip rule show

# Check pod interfaces
kubectl exec <pod> -n <ns> -- ip addr show net1

# Check VLAN Service
kubectl get svc <pod>-vlan -n <ns>
kubectl get endpoints <pod>-vlan -n <ns>
```
