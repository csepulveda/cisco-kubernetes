# Arquitectura del Sistema

## Vision general

El sistema se compone de tres capas principales:

1. **Capa de Kubernetes**: Cluster K3s con CRDs declarativos y un operador en Go
2. **Capa de red fisica**: Switch Catalyst (L2) + Router 4331 (L3, ACLs, DHCP)
3. **Capa de integracion**: Operador que traduce CRDs a configuracion de red via RESTCONF

## Principios de diseno

- **Declarativo**: Todo se define en CRDs. El operador reconcilia el estado deseado con el estado real.
- **Deny-all por defecto**: El trafico inter-VLAN esta bloqueado. Solo se permite lo que se declara explicitamente.
- **Lifecycle completo**: Crear CRD = configurar router. Borrar CRD = limpiar router (con proteccion via finalizers).
- **Reconciliacion continua**: El operador verifica periodicamente que el router refleja los CRDs.
- **Dos planos de red**: Flannel para internals de K8s, VLANs para trafico de aplicacion.

## Diagrama de arquitectura

```
+------------------------------------------------------------------+
|                        KUBERNETES CLUSTER                         |
|                                                                   |
|  +------------------+    +------------------+                     |
|  | CiscoVLAN CRD    |    | VLANPolicy CRD   |                    |
|  | - vlanId: 10     |    | - src: vlan10     |                    |
|  | - cidr: 172.16.. |    | - dst: vlan20     |                    |
|  | - dhcpRange      |    | - rules: tcp/5432 |                    |
|  +--------+---------+    +--------+----------+                    |
|           |                       |                               |
|           v                       v                               |
|  +------------------------------------------------+              |
|  |           CISCO VLAN OPERATOR (Go)              |              |
|  |                                                  |              |
|  |  +-------------+  +-------------+  +-----------+ |             |
|  |  | VLAN        |  | ACL         |  | Service   | |             |
|  |  | Controller  |  | Controller  |  | Discovery | |             |
|  |  +------+------+  +------+------+  | Controller| |             |
|  |         |                |          +-----+-----+ |             |
|  |         |                |                |       |             |
|  |         v                v                v       |             |
|  |  +-------------+  +-------------+  +-----------+ |             |
|  |  | RESTCONF    |  | Multus      |  | Headless  | |             |
|  |  | Client      |  | NAD Manager |  | Service   | |             |
|  |  +------+------+  +------+------+  | Manager   | |             |
|  |         |                |          +-----------+ |             |
|  +---------|----------------|------------------------+             |
|            |                |                                     |
+------------|----------------|-------------------------------------+
             |                |
             v                v
      +------+------+  +-----+-------+
      | Router 4331 |  | Pod Network |
      | RESTCONF    |  | Multus+     |
      | API         |  | macvlan     |
      +-------------+  +-------------+
```

## Planos de red

### Plano de Management (flannel / VLAN 1)

| Aspecto | Detalle |
|---------|---------|
| Red | 192.168.200.0/24 |
| NIC | NIC1 de cada nodo |
| Switch port | Access VLAN 1 |
| Proposito | K8s API, CoreDNS, etcd, flannel overlay |
| Pod interface | `eth0` (10.42.x.x) |
| K3s CIDRs | Pods: 10.42.0.0/16, Services: 10.43.0.0/16 |

### Plano de Datos (VLANs / router-on-a-stick)

| Aspecto | Detalle |
|---------|---------|
| Red | 172.16.x.0/24 por VLAN |
| NIC | NIC2 de cada nodo (trunk) |
| Switch port | Trunk (all VLANs) |
| Proposito | Trafico de aplicacion aislado |
| Pod interface | `net1` (172.16.x.x via DHCP) |
| Gateway | Router 4331 (primera IP de cada subnet) |
| DHCP | Router 4331 (pool por VLAN) |
| ACLs | Router 4331 (por subinterfaz) |

### Separacion de trafico

```
Pod (2 interfaces de red)
+------------------------------------------+
| eth0: 10.42.1.5 (flannel)               |  --> CoreDNS, K8s API, etcd
|   NIC1 -> Switch VLAN 1 access          |      Service discovery (192.168.200.0/24)
|                                          |
| net1: 172.16.10.105 (VLAN 10 via DHCP)  |  --> Trafico app-to-app
|   NIC2 -> Switch trunk -> Router         |      ACLs, aislamiento
+------------------------------------------+

Routing table del pod:
  172.16.0.0/12  -> via 172.16.10.1 dev net1   (trafico VLAN -> router)
  10.42.0.0/16   -> via eth0                    (flannel pods)
  10.43.0.0/16   -> via eth0                    (flannel services)
  0.0.0.0/0      -> via eth0                    (default / internet mgmt)
```

## Flujo de creacion de VLAN

```
Usuario aplica CiscoVLAN CRD
         |
         v
Operador detecta nuevo CRD
         |
         +---> 1. RESTCONF: Crear subinterfaz en router (GiX/X/X.{vlanId})
         |         - encapsulation dot1Q {vlanId}
         |         - ip address {gateway} {mask}
         |         - ip access-group VLAN{id}_ACL in
         |
         +---> 2. RESTCONF: Crear pool DHCP
         |         - network {cidr}
         |         - default-router {gateway}
         |         - dns-server {gateway}
         |
         +---> 3. RESTCONF: Crear ACL base (deny-all inter-VLAN)
         |         - permit ip {cidr} {cidr}  (intra-VLAN)
         |         - deny ip {cidr} {otras VLANs}
         |         - permit ip any any (internet)
         |
         +---> 4. K8s: Crear NetworkAttachmentDefinition (Multus)
         |         - type: macvlan
         |         - master: eth1 (NIC2)
         |         - vlan: {vlanId}
         |         - ipam: dhcp
         |         - routes: 172.16.0.0/12 via {gateway}
         |
         +---> 5. Actualizar ACLs de VLANs existentes
                   (agregar deny hacia la nueva VLAN)
```

## Flujo de creacion de VLANPolicy

```
Usuario aplica VLANPolicy CRD
         |
         v
Operador detecta nuevo CRD
         |
         +---> 1. Validar que source y destination VLANs existen
         |
         +---> 2. RESTCONF: Actualizar ACL de source VLAN
         |         - Insertar permit rules ANTES del deny
         |         - permit {proto} {src_cidr} {dst_cidr} eq {port}
         |
         +---> 3. RESTCONF: Actualizar ACL de destination VLAN
         |         - Insertar return traffic rules
         |         - permit {proto} {dst_cidr} {src_cidr} established
         |
         +---> 4. Actualizar status del CRD (Applied/Error)
```

## Flujo de borrado (con finalizers)

```
Usuario borra CiscoVLAN CRD
         |
         v
Operador detecta deletionTimestamp
         |
         +---> 1. Verificar que no hay pods/deployments usando esta VLAN
         |         Si hay -> bloquear borrado, reportar en status
         |
         +---> 2. Verificar que no hay VLANPolicies referenciando esta VLAN
         |         Si hay -> bloquear borrado, reportar en status
         |
         +---> 3. Si limpio:
         |         a. RESTCONF: Eliminar subinterfaz
         |         b. RESTCONF: Eliminar pool DHCP
         |         c. RESTCONF: Eliminar ACL
         |         d. RESTCONF: Actualizar ACLs de otras VLANs (quitar deny)
         |         e. K8s: Eliminar NetworkAttachmentDefinition
         |         f. Remover finalizer -> CRD se borra
```

## Reconciliacion

El operador ejecuta un loop de reconciliacion periodico:

1. **Lee el estado deseado** desde los CRDs (CiscoVLAN + VLANPolicy)
2. **Lee el estado actual** del router via RESTCONF (subinterfaces, DHCP pools, ACLs)
3. **Compara** ambos estados
4. **Aplica diferencias**:
   - Subinterfaz faltante -> crearla
   - ACL desactualizada -> reescribirla
   - Pool DHCP incorrecto -> corregirlo
5. **Reporta** el estado en el `.status` de cada CRD

### Intervalo de reconciliacion

- **Event-driven**: Reconcilia inmediatamente al detectar cambios en CRDs
- **Periodico**: Cada 5 minutos (configurable) hace reconciliacion completa contra el router
- **On-error retry**: Si falla la comunicacion con el router, reintenta con backoff exponencial

## Ingress (DMZ)

El trafico externo entra al cluster a traves de una VLAN dedicada (DMZ):

```
Internet -> Router 4331 -> VLAN 100 (DMZ) -> Ingress Controller
                                                    |
                                              Router (ACL)
                                                    |
                                              VLAN del pod destino
```

- El Ingress Controller (Traefik/Nginx) corre en una VLAN DMZ dedicada
- Se crean VLANPolicies desde la DMZ hacia cada VLAN de aplicacion
- Solo se exponen los puertos necesarios (80, 443, etc.)
- El trafico externo siempre pasa por el router y las ACLs

### CRD para DMZ

```yaml
apiVersion: cisco.io/v1alpha1
kind: CiscoVLAN
metadata:
  name: vlan-dmz
spec:
  vlanId: 100
  cidr: "172.16.100.0/24"
  gateway: "172.16.100.1"
  dhcpRange:
    start: "172.16.100.100"
    end: "172.16.100.200"
---
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: dmz-to-backend
spec:
  source: vlan-dmz
  destination: vlan-backend
  rules:
    - protocol: tcp
      ports: [8080]
```
