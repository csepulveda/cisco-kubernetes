# Especificacion de CRDs

## Resumen

| CRD | API Group | Version | Scope | Descripcion |
|-----|-----------|---------|-------|-------------|
| CiscoVLAN | cisco.io | v1alpha1 | Cluster | Define una VLAN con su configuracion de red |
| VLANPolicy | cisco.io | v1alpha1 | Cluster | Define reglas de acceso entre VLANs |

Ambos CRDs son **Cluster-scoped** (no pertenecen a un namespace) porque las VLANs y ACLs son recursos de infraestructura de red que aplican a todo el cluster.

---

## CiscoVLAN

### Definicion

```yaml
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: ciscovlans.cisco.io
spec:
  group: cisco.io
  names:
    kind: CiscoVLAN
    listKind: CiscoVLANList
    plural: ciscovlans
    singular: ciscovlan
    shortNames:
      - cvlan
  scope: Cluster
  versions:
    - name: v1alpha1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              required:
                - vlanId
                - cidr
                - dhcpRange
              properties:
                vlanId:
                  type: integer
                  minimum: 2
                  maximum: 4094
                  description: "VLAN ID (802.1Q). Rango 2-4094. VLAN 1 esta reservada para management."
                cidr:
                  type: string
                  pattern: '^(\d{1,3}\.){3}\d{1,3}/\d{1,2}$'
                  description: "Subnet CIDR para esta VLAN. Debe estar dentro de 172.16.0.0/12."
                gateway:
                  type: string
                  pattern: '^(\d{1,3}\.){3}\d{1,3}$'
                  description: "IP del gateway (router). Si se omite, se usa la primera IP del CIDR."
                dhcpRange:
                  type: object
                  required:
                    - start
                    - end
                  properties:
                    start:
                      type: string
                      pattern: '^(\d{1,3}\.){3}\d{1,3}$'
                      description: "Primera IP del rango DHCP."
                    end:
                      type: string
                      pattern: '^(\d{1,3}\.){3}\d{1,3}$'
                      description: "Ultima IP del rango DHCP."
                  description: "Rango de IPs para el pool DHCP del router."
            status:
              type: object
              properties:
                state:
                  type: string
                  enum:
                    - Pending
                    - Configuring
                    - Active
                    - Error
                    - Deleting
                  description: "Estado actual de la VLAN en el router."
                message:
                  type: string
                  description: "Mensaje descriptivo del estado actual o error."
                routerSubinterface:
                  type: string
                  description: "Nombre de la subinterfaz creada en el router."
                activePods:
                  type: integer
                  description: "Numero de pods actualmente usando esta VLAN."
                lastReconciled:
                  type: string
                  format: date-time
                  description: "Ultima vez que se reconcilio con el router."
      subresources:
        status: {}
      additionalPrinterColumns:
        - name: VLAN-ID
          type: integer
          jsonPath: .spec.vlanId
        - name: CIDR
          type: string
          jsonPath: .spec.cidr
        - name: Gateway
          type: string
          jsonPath: .spec.gateway
        - name: State
          type: string
          jsonPath: .status.state
        - name: Pods
          type: integer
          jsonPath: .status.activePods
        - name: Age
          type: date
          jsonPath: .metadata.creationTimestamp
```

### Ejemplo de uso

```yaml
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
```

### Output de kubectl

```
$ kubectl get ciscovlans
NAME            VLAN-ID   CIDR              GATEWAY       STATE    PODS   AGE
vlan-backend    10        172.16.10.0/24    172.16.10.1   Active   3      2d
vlan-database   20        172.16.20.0/24    172.16.20.1   Active   1      2d
vlan-dmz        100       172.16.100.0/24   172.16.100.1  Active   2      2d
```

### Validaciones del operador

| Regla | Descripcion |
|-------|-------------|
| VLAN ID unico | No puede haber dos CiscoVLAN con el mismo vlanId |
| CIDR unico | No puede haber overlap entre CIDRs de distintas VLANs |
| CIDR en rango | El CIDR debe estar dentro de 172.16.0.0/12 |
| Gateway en CIDR | El gateway debe pertenecer al CIDR definido |
| DHCP en CIDR | El rango DHCP debe estar dentro del CIDR |
| DHCP no incluye gateway | El rango DHCP no debe incluir la IP del gateway |
| VLAN 1 reservada | vlanId: 1 no esta permitido (management) |

### Finalizer

El operador agrega el finalizer `cisco.io/vlan-protection` al CRD. Al intentar borrar:

1. Verifica `status.activePods == 0`
2. Verifica que no existan VLANPolicies que referencien esta VLAN
3. Si hay dependencias -> bloquea borrado, actualiza `status.message`
4. Si esta limpio -> limpia router -> remueve finalizer -> CRD se borra

---

## VLANPolicy

### Definicion

```yaml
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: vlanpolicies.cisco.io
spec:
  group: cisco.io
  names:
    kind: VLANPolicy
    listKind: VLANPolicyList
    plural: vlanpolicies
    singular: vlanpolicy
    shortNames:
      - vpol
  scope: Cluster
  versions:
    - name: v1alpha1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              required:
                - source
                - destination
                - rules
              properties:
                source:
                  type: string
                  description: "Nombre del CiscoVLAN de origen (metadata.name)."
                destination:
                  type: string
                  description: "Nombre del CiscoVLAN de destino (metadata.name)."
                rules:
                  type: array
                  minItems: 1
                  items:
                    type: object
                    required:
                      - protocol
                      - ports
                    properties:
                      protocol:
                        type: string
                        enum:
                          - tcp
                          - udp
                          - icmp
                        description: "Protocolo de la regla."
                      ports:
                        type: array
                        items:
                          type: integer
                          minimum: 1
                          maximum: 65535
                        description: "Lista de puertos permitidos. Ignorado si protocol es icmp."
                  description: "Lista de reglas de acceso."
            status:
              type: object
              properties:
                state:
                  type: string
                  enum:
                    - Pending
                    - Applied
                    - Error
                  description: "Estado de la policy en el router."
                message:
                  type: string
                  description: "Mensaje descriptivo del estado."
                aclEntries:
                  type: integer
                  description: "Numero de entradas ACL generadas en el router."
                lastReconciled:
                  type: string
                  format: date-time
                  description: "Ultima reconciliacion."
      subresources:
        status: {}
      additionalPrinterColumns:
        - name: Source
          type: string
          jsonPath: .spec.source
        - name: Destination
          type: string
          jsonPath: .spec.destination
        - name: State
          type: string
          jsonPath: .status.state
        - name: ACL-Entries
          type: integer
          jsonPath: .status.aclEntries
        - name: Age
          type: date
          jsonPath: .metadata.creationTimestamp
```

### Ejemplos de uso

#### Permitir acceso a base de datos

```yaml
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: backend-to-database
spec:
  source: vlan-backend       # VLAN 10
  destination: vlan-database  # VLAN 20
  rules:
    - protocol: tcp
      ports: [5432]           # PostgreSQL
    - protocol: tcp
      ports: [6379]           # Redis
```

#### Permitir DMZ a backend

```yaml
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: dmz-to-backend
spec:
  source: vlan-dmz            # VLAN 100
  destination: vlan-backend   # VLAN 10
  rules:
    - protocol: tcp
      ports: [8080, 8443]     # HTTP/HTTPS del backend
```

#### Permitir ping para debugging

```yaml
apiVersion: cisco.io/v1alpha1
kind: VLANPolicy
metadata:
  name: monitoring-ping-all
spec:
  source: vlan-monitoring     # VLAN 30
  destination: vlan-backend   # VLAN 10
  rules:
    - protocol: icmp
      ports: []               # No aplica para ICMP
    - protocol: tcp
      ports: [9090, 9100]     # Prometheus metrics
```

### Output de kubectl

```
$ kubectl get vlanpolicies
NAME                  SOURCE          DESTINATION      STATE     ACL-ENTRIES   AGE
backend-to-database   vlan-backend    vlan-database    Applied   4             1d
dmz-to-backend        vlan-dmz        vlan-backend     Applied   4             1d
monitoring-ping-all   vlan-monitoring vlan-backend     Applied   6             1d
```

### Validaciones del operador

| Regla | Descripcion |
|-------|-------------|
| Source existe | El CiscoVLAN referenciado en source debe existir |
| Destination existe | El CiscoVLAN referenciado en destination debe existir |
| Source != Destination | No tiene sentido crear policy intra-VLAN (ya esta permitido) |
| Puertos validos | Cada puerto debe estar entre 1-65535 |
| No duplicados | No puede haber dos VLANPolicies con mismo source+destination (se deben mergear en una sola) |

### Traduccion a ACLs del router

Para la policy `backend-to-database` (VLAN 10 -> VLAN 20, TCP 5432 + TCP 6379):

```
! ACL de VLAN 10 (source) - se insertan ANTES del deny
ip access-list extended VLAN10_ACL
 10 permit tcp 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255 eq 5432
 20 permit tcp 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255 eq 6379
 30 permit ip 172.16.10.0 0.0.0.255 172.16.10.0 0.0.0.255
 40 deny   ip 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255
 50 deny   ip 172.16.10.0 0.0.0.255 172.16.30.0 0.0.0.255
 1000 permit ip any any

! ACL de VLAN 20 (destination) - return traffic
ip access-list extended VLAN20_ACL
 10 permit tcp 172.16.20.0 0.0.0.255 172.16.10.0 0.0.0.255 established
 20 permit ip 172.16.20.0 0.0.0.255 172.16.20.0 0.0.0.255
 30 deny   ip 172.16.20.0 0.0.0.255 172.16.10.0 0.0.0.255
 40 deny   ip 172.16.20.0 0.0.0.255 172.16.30.0 0.0.0.255
 1000 permit ip any any
```

> Las reglas se numeran con saltos de 10 para permitir insercion futura sin reordenar.

---

## Annotation para Deployments

Los Deployments/Pods se asocian a una VLAN mediante una annotation:

```yaml
annotations:
  cisco.io/vlan: "vlan-backend"   # nombre del CiscoVLAN CRD
```

### Comportamiento del operador al detectar la annotation

1. Valida que el CiscoVLAN referenciado existe y esta en estado `Active`
2. Inyecta la annotation de Multus: `k8s.v1.cni.cncf.io/networks: <nad-name>`
3. El pod obtiene una segunda interfaz `net1` en la VLAN
4. El pod recibe IP via DHCP del router
5. El operador actualiza `status.activePods` del CiscoVLAN
6. El operador crea/actualiza el Endpoints del headless Service con la IP VLAN

### Webhook de admision (Mutating)

El operador incluye un **Mutating Admission Webhook** que:

1. Intercepta creacion de pods con annotation `cisco.io/vlan`
2. Inyecta automaticamente la annotation de Multus
3. Valida que la VLAN existe y esta activa
4. Rechaza el pod si la VLAN no existe o esta en estado Error

---

## Recurso de configuracion del operador

### CiscoRouterConfig (Singleton)

```yaml
apiVersion: cisco.io/v1alpha1
kind: CiscoRouterConfig
metadata:
  name: default
spec:
  router:
    host: "192.168.200.1"
    port: 443
    credentialsSecret:
      name: cisco-router-credentials
      namespace: cisco-operator-system
    trunkInterface: "GigabitEthernet0/0/0"
  reconciliation:
    intervalMinutes: 5
    retryBackoffSeconds: 30
    maxRetries: 3
  vlanDefaults:
    cidrPrefix: "172.16"
    dhcpLeaseHours: 12
```

### Secret de credenciales

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: cisco-router-credentials
  namespace: cisco-operator-system
type: Opaque
stringData:
  username: "admin"
  password: "cisco-router-password"
```
