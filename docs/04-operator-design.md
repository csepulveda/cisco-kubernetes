# Diseno del Operador

## Stack tecnologico

| Componente | Tecnologia |
|------------|-----------|
| Lenguaje | Go 1.22+ |
| Framework | Kubebuilder v4 |
| RESTCONF client | net/http + encoding/json (nativo Go) |
| Testing | Ginkgo + Gomega (estandar kubebuilder) |
| Container | Distroless (gcr.io/distroless/static) |
| Deployment | Helm chart |

## Estructura del proyecto

```
cisco-kubernetes-operator/
├── api/
│   └── v1alpha1/
│       ├── ciscovlan_types.go          # CiscoVLAN CRD types
│       ├── vlanpolicy_types.go         # VLANPolicy CRD types
│       ├── ciscorouter_config_types.go # CiscoRouterConfig types
│       ├── groupversion_info.go
│       └── zz_generated.deepcopy.go
├── cmd/
│   └── main.go
├── internal/
│   ├── controller/
│   │   ├── ciscovlan_controller.go     # Reconciler para CiscoVLAN
│   │   ├── vlanpolicy_controller.go    # Reconciler para VLANPolicy
│   │   └── pod_controller.go           # Watch de pods con annotation
│   ├── cisco/
│   │   ├── restconf_client.go          # Cliente RESTCONF generico
│   │   ├── subinterface.go             # CRUD subinterfaces
│   │   ├── dhcp.go                     # CRUD pools DHCP
│   │   ├── acl.go                      # CRUD ACLs
│   │   └── models.go                   # Structs YANG/JSON
│   ├── network/
│   │   ├── nad_manager.go              # NetworkAttachmentDefinition manager
│   │   └── service_manager.go          # Headless service + endpoints manager
│   ├── reconciler/
│   │   └── state_reconciler.go         # Reconciliacion periodica
│   └── webhook/
│       └── pod_mutating_webhook.go     # Mutating webhook para pods
├── config/
│   ├── crd/                            # CRD manifests generados
│   ├── rbac/                           # RBAC roles
│   ├── manager/                        # Deployment del operador
│   ├── webhook/                        # Webhook config
│   └── samples/                        # Ejemplos de CRDs
├── charts/
│   └── cisco-vlan-operator/            # Helm chart
├── test/
│   ├── e2e/                            # Tests end-to-end
│   └── integration/                    # Tests de integracion
├── Dockerfile
├── Makefile
├── go.mod
└── go.sum
```

## Controllers

### CiscoVLAN Controller

Responsable de reconciliar el estado de los CiscoVLAN CRDs con la configuracion del router.

```
Trigger: Crear/Actualizar/Borrar CiscoVLAN CRD
         Timer periodico (cada 5 min)

Reconcile(ctx, req):
  1. Fetch CiscoVLAN CR
  2. Si tiene deletionTimestamp:
     a. Verificar activePods == 0
     b. Verificar no hay VLANPolicies referenciando
     c. Si hay dependencias -> update status.message, requeue
     d. Si limpio:
        - DELETE subinterfaz via RESTCONF
        - DELETE pool DHCP via RESTCONF
        - DELETE ACL via RESTCONF
        - UPDATE ACLs de otras VLANs (quitar deny rules)
        - DELETE NetworkAttachmentDefinition
        - REMOVE finalizer
     e. Return
  3. Agregar finalizer si no existe
  4. Update status -> Configuring
  5. RESTCONF: Crear/actualizar subinterfaz
  6. RESTCONF: Crear/actualizar pool DHCP
  7. RESTCONF: Crear/actualizar ACL base
  8. K8s: Crear/actualizar NetworkAttachmentDefinition
  9. RESTCONF: Actualizar ACLs de otras VLANs (agregar deny hacia esta)
  10. Update status -> Active
  11. Requeue after 5 min (reconciliacion periodica)
```

### VLANPolicy Controller

Responsable de traducir las policies a ACLs en el router.

```
Trigger: Crear/Actualizar/Borrar VLANPolicy CRD
         Timer periodico (cada 5 min)

Reconcile(ctx, req):
  1. Fetch VLANPolicy CR
  2. Si tiene deletionTimestamp:
     a. RESTCONF: Remover permit rules de la ACL source
     b. RESTCONF: Remover established rules de la ACL destination
     c. REMOVE finalizer
     d. Return
  3. Agregar finalizer si no existe
  4. Validar source y destination CiscoVLANs existen y estan Active
     Si no -> update status Error, requeue
  5. Construir lista de ACL entries:
     Para cada rule:
       - Entry en ACL source: permit {proto} {src_cidr} {dst_cidr} eq {port}
       - Entry en ACL dest: permit {proto} {dst_cidr} {src_cidr} established
       - Si ICMP: permit icmp {src_cidr} {dst_cidr} / permit icmp {dst_cidr} {src_cidr}
  6. RESTCONF: Actualizar ACL source (insertar antes de deny)
  7. RESTCONF: Actualizar ACL destination (insertar established)
  8. Update status -> Applied, aclEntries: N
  9. Requeue after 5 min
```

### Pod Controller

Observa pods con annotation `cisco.io/vlan` para mantener el service discovery.

```
Trigger: Crear/Actualizar/Borrar Pod con annotation cisco.io/vlan

Reconcile(ctx, req):
  1. Fetch Pod
  2. Obtener annotation cisco.io/vlan -> vlanName
  3. Fetch CiscoVLAN CR
  4. Si pod creado/actualizado:
     a. Esperar a que el pod tenga IP en net1 (VLAN interface)
     b. Actualizar Endpoints del headless Service con la IP VLAN
     c. Actualizar CiscoVLAN status.activePods (incrementar)
  5. Si pod borrado:
     a. Remover IP del Endpoints
     b. Actualizar CiscoVLAN status.activePods (decrementar)
```

## Cliente RESTCONF

### Endpoints usados

El router Cisco 4331 con IOS-XE expone RESTCONF en:

```
Base URL: https://{router_ip}:443/restconf
Content-Type: application/yang-data+json
Authentication: Basic Auth (username:password)
```

| Operacion | Metodo | Path RESTCONF |
|-----------|--------|---------------|
| Crear subinterfaz | PUT | `/data/ietf-interfaces:interfaces/interface={name}.{vlanId}` |
| Leer subinterfaz | GET | `/data/ietf-interfaces:interfaces/interface={name}.{vlanId}` |
| Borrar subinterfaz | DELETE | `/data/ietf-interfaces:interfaces/interface={name}.{vlanId}` |
| Crear DHCP pool | PUT | `/data/Cisco-IOS-XE-dhcp:native/ip/dhcp/pool={poolName}` |
| Leer DHCP pool | GET | `/data/Cisco-IOS-XE-dhcp:native/ip/dhcp/pool={poolName}` |
| Borrar DHCP pool | DELETE | `/data/Cisco-IOS-XE-dhcp:native/ip/dhcp/pool={poolName}` |
| Crear/actualizar ACL | PUT | `/data/Cisco-IOS-XE-acl:native/ip/access-list/extended={aclName}` |
| Leer ACL | GET | `/data/Cisco-IOS-XE-acl:native/ip/access-list/extended={aclName}` |
| Borrar ACL | DELETE | `/data/Cisco-IOS-XE-acl:native/ip/access-list/extended={aclName}` |
| Leer running config | GET | `/data/Cisco-IOS-XE-native:native` |

### Modelo de datos - Subinterfaz

```json
{
  "ietf-interfaces:interface": {
    "name": "GigabitEthernet0/0/0.10",
    "type": "iana-if-type:l2vlan",
    "enabled": true,
    "ietf-ip:ipv4": {
      "address": [
        {
          "ip": "172.16.10.1",
          "netmask": "255.255.255.0"
        }
      ]
    },
    "Cisco-IOS-XE-native:encapsulation": {
      "dot1Q": {
        "vlan-id": 10
      }
    }
  }
}
```

### Modelo de datos - DHCP Pool

```json
{
  "Cisco-IOS-XE-dhcp:pool": {
    "id": "VLAN10_POOL",
    "network": {
      "number": "172.16.10.0",
      "mask": "255.255.255.0"
    },
    "default-router": {
      "default-router-list": ["172.16.10.1"]
    },
    "dns-server": {
      "dns-server-list": ["172.16.10.1"]
    },
    "lease": {
      "days": 0,
      "hours": 12
    }
  }
}
```

### Modelo de datos - ACL

```json
{
  "Cisco-IOS-XE-acl:extended": {
    "name": "VLAN10_ACL",
    "access-list-seq-rule": [
      {
        "sequence": "10",
        "ace-rule": {
          "action": "permit",
          "protocol": "tcp",
          "ipv4-address": "172.16.10.0",
          "mask": "0.0.0.255",
          "dest-ipv4-address": "172.16.20.0",
          "dest-mask": "0.0.0.255",
          "dst-eq": 5432
        }
      },
      {
        "sequence": "100",
        "ace-rule": {
          "action": "permit",
          "protocol": "ip",
          "ipv4-address": "172.16.10.0",
          "mask": "0.0.0.255",
          "dest-ipv4-address": "172.16.10.0",
          "dest-mask": "0.0.0.255"
        }
      },
      {
        "sequence": "200",
        "ace-rule": {
          "action": "deny",
          "protocol": "ip",
          "ipv4-address": "172.16.10.0",
          "mask": "0.0.0.255",
          "dest-ipv4-address": "172.16.20.0",
          "dest-mask": "0.0.0.255"
        }
      },
      {
        "sequence": "1000",
        "ace-rule": {
          "action": "permit",
          "protocol": "ip",
          "any": true,
          "dest-any": true
        }
      }
    ]
  }
}
```

## Mutating Admission Webhook

### Proposito

Intercepta la creacion de pods que tienen la annotation `cisco.io/vlan` y:

1. Valida que el CiscoVLAN referenciado existe y esta `Active`
2. Inyecta la annotation de Multus: `k8s.v1.cni.cncf.io/networks: <nad-name>`
3. Si la VLAN no existe o no esta activa, **rechaza** el pod con un mensaje de error

### Flujo

```
kubectl apply deployment
        |
        v
  API Server recibe pod spec
        |
        v
  Mutating Webhook intercepta
        |
        +-- Lee annotation cisco.io/vlan
        +-- Busca CiscoVLAN CR
        +-- Valida estado Active
        +-- Inyecta annotation Multus
        +-- Permite creacion
        |
        v
  Pod se crea con dos interfaces:
    eth0 (flannel) + net1 (VLAN via Multus)
```

## Manejo de errores

### Comunicacion con el router

| Escenario | Accion |
|-----------|--------|
| Router inalcanzable | Retry con backoff exponencial. Status: Error. Event warning. |
| RESTCONF retorna 4xx | Log error, update status Error con mensaje. No retry automatico. |
| RESTCONF retorna 5xx | Retry con backoff exponencial (max 3 intentos). |
| Timeout | Retry despues de 30 segundos. |
| Configuracion parcial (fallo a mitad) | Requeue para reconciliacion completa en el proximo ciclo. |

### Consistencia

El operador usa un enfoque **idempotente**: cada reconciliacion reescribe el estado completo esperado en el router. Si algo fallo parcialmente, la proxima reconciliacion lo corrige.

Orden de operaciones al crear VLAN:
1. Subinterfaz (si falla, no se crea nada mas)
2. DHCP pool (depende de la subinterfaz)
3. ACL (independiente)
4. Aplicar ACL a subinterfaz
5. NetworkAttachmentDefinition (K8s side)

Si el paso 3 falla, en la proxima reconciliacion:
- Paso 1: ya existe -> no-op (idempotente)
- Paso 2: ya existe -> no-op
- Paso 3: se reintenta

## Reconciliacion periodica

Cada 5 minutos (configurable), el operador:

```
1. Lista todos los CiscoVLAN CRDs
2. Para cada VLAN:
   a. GET subinterfaz via RESTCONF
   b. GET DHCP pool via RESTCONF
   c. GET ACL via RESTCONF
   d. Compara con estado deseado (CRD spec)
   e. Si hay diferencias:
      - Log warning "drift detected"
      - Reescribe configuracion correcta
      - Update status.lastReconciled
3. Lista todos los VLANPolicy CRDs
4. Para cada policy:
   a. Verifica que las ACL entries existen
   b. Si faltan -> las recrea
```

### Eventos de Kubernetes

El operador emite eventos para visibilidad:

| Tipo | Razon | Mensaje |
|------|-------|---------|
| Normal | VLANCreated | "VLAN 10 configured on router (subinterfaz, DHCP, ACL)" |
| Normal | VLANDeleted | "VLAN 10 removed from router" |
| Normal | PolicyApplied | "ACL rules for VLAN10->VLAN20 applied" |
| Warning | ReconcileDrift | "Drift detected on VLAN 10 ACL, correcting" |
| Warning | RouterUnreachable | "Cannot connect to router at 192.168.200.1" |
| Warning | DeletionBlocked | "Cannot delete VLAN 10: 3 active pods" |

## Metricas (futuro)

Para observabilidad, el operador podria exponer metricas Prometheus:

- `cisco_vlans_total`: Numero total de VLANs configuradas
- `cisco_policies_total`: Numero total de policies
- `cisco_reconcile_duration_seconds`: Duracion de reconciliaciones
- `cisco_restconf_requests_total`: Requests al router (por metodo, status)
- `cisco_reconcile_drift_total`: Cantidad de drifts detectados
