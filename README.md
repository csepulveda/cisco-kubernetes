# Cisco Kubernetes VLAN Operator

Operador de Kubernetes escrito en Go que integra un cluster K3s con infraestructura de red Cisco (Router 4331 + Switch Catalyst) para proveer aislamiento de red a nivel de VLAN entre aplicaciones, controlado mediante CRDs nativos de Kubernetes.

## Problema que resuelve

En un cluster Kubernetes, los pods pueden comunicarse libremente entre sí por defecto. Las NetworkPolicies nativas de Kubernetes operan a nivel de CNI (software), pero no integran con la infraestructura de red física.

Este operador permite:
- **Aislar aplicaciones en VLANs dedicadas** usando infraestructura Cisco real
- **Controlar el tráfico inter-VLAN** mediante ACLs configuradas automáticamente en el router
- **Gestionar todo desde Kubernetes** usando CRDs declarativos (GitOps-friendly)

## Arquitectura de alto nivel

```
                        INTERNET
                           |
                    +------+------+
                    | Router 4331 |  <-- RESTCONF API
                    |  ACLs/DHCP  |      (controlado por el operador)
                    |  NAT/Fwd   |
                    +------+------+
                           | trunk
                    +------+---------------------------+
                    |        Switch Catalyst             |
                    |  trunk    trunk    trunk   access   |
                    +---+--------+--------+-------+-----+
                    NIC2|    NIC2|    NIC2|   NIC1| (VLAN 1)
                   +----+-+ +---+--+ +---+--+   |
                   |Node 1| |Node 2| |Node 3|   | management
                   |K3s   | |K3s   | |K3s   |   | 192.168.200.x
                   +------+ +------+ +------+
```

## CRDs

| CRD | Descripcion |
|-----|------------|
| `CiscoVLAN` | Define una VLAN: ID, CIDR, rango DHCP. El operador crea la subinterfaz, pool DHCP y ACL base en el router. |
| `VLANPolicy` | Define reglas de acceso entre VLANs (similar a AWS Security Groups). El operador traduce a ACLs en el router. |

## Ejemplo rapido

```yaml
# Crear VLAN para backend
apiVersion: cisco.io/v1alpha1
kind: CiscoVLAN
metadata:
  name: vlan-backend
spec:
  vlanId: 10
  cidr: "172.16.10.0/24"
  gateway: "172.16.10.1"
  dhcpRange:
    start: "172.16.10.100"
    end: "172.16.10.200"
---
# Deployment asociado a la VLAN
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api-server
  annotations:
    cisco.io/vlan: "vlan-backend"
spec:
  replicas: 2
  template:
    metadata:
      annotations:
        cisco.io/vlan: "vlan-backend"
    spec:
      containers:
        - name: api
          image: my-api:latest
---
# Permitir trafico de backend a database
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: backend-to-db
spec:
  source: vlan-backend
  destination: vlan-database
  rules:
    - protocol: tcp
      ports: [5432, 6379]
```

## Componentes clave

- **Operador (Go)**: Reconcilia CRDs con la config del router via RESTCONF
- **Multus CNI + macvlan**: Agrega interfaces VLAN a los pods
- **DHCP del router**: Asigna IPs a los pods en cada VLAN
- **Headless Services**: Service discovery usando IPs VLAN
- **Finalizers**: Previenen borrado de VLANs con recursos activos

## Documentacion

| Documento | Contenido |
|-----------|-----------|
| [Arquitectura](docs/01-architecture.md) | Diseno detallado del sistema |
| [Topologia de Red](docs/02-network-topology.md) | Topologia fisica y logica |
| [Especificacion de CRDs](docs/03-crd-specifications.md) | Definicion completa de los CRDs |
| [Diseno del Operador](docs/04-operator-design.md) | Logica interna, reconciliacion, RESTCONF |
| [Setup de K3s](docs/05-k3s-setup.md) | Guia de instalacion del cluster |
| [Config de Red Cisco](docs/06-cisco-network-setup.md) | Configuracion manual del switch y router base |

## Stack tecnologico

- **Kubernetes**: K3s (lightweight)
- **Operador**: Go + kubebuilder
- **CNI**: Flannel (default) + Multus + macvlan
- **Router**: Cisco 4331 (IOS-XE) via RESTCONF
- **Switch**: Cisco Catalyst (configuracion manual)
- **OS Nodos**: Ubuntu 24.04

## Licencia

TBD - Proyecto con intencion de ser open source.
