# Topologia de Red

## Inventario de equipos

| Equipo | Modelo | Rol | IP Management (192.168.200.0/24) |
|--------|--------|-----|----------------------------------|
| Router | Cisco 4331 | Gateway, inter-VLAN routing, DHCP, ACLs, NAT | 192.168.200.1 (LAN) / 192.168.100.254 (WAN) |
| Switch | Cisco Catalyst | L2 switching, VLANs, trunk | 192.168.200.2 |
| Node 1 | Mini PC | K3s server + worker | 192.168.200.11 |
| Node 2 | Mini PC | K3s server + worker | 192.168.200.12 |
| Node 3 | Mini PC | K3s server + worker | 192.168.200.13 |

### Especificaciones de nodos

| Nodo | CPU | RAM | NIC interna (management/flannel) | NIC externa (trunk/VLANs) | Rol K3s |
|------|-----|-----|----------------------------------|---------------------------|---------|
| Node 1 | 8 vCPU | 32 GB | enp1s0 | enp2s0 | Server (init) + Worker |
| Node 2 | 8 vCPU | 24 GB | enp1s0 | enp2s0 | Server + Worker |
| Node 3 | 4 vCPU | 16 GB | enp1s0f0 (Realtek 1G, onboard) | enp2s0 (2.5G, M.2) | Server + Worker |

> **Convencion**: La NIC interna (onboard) se usa siempre para management/flannel. La NIC externa (PCIe/M.2/USB) se usa para trunk/VLANs. Verificar nombres con `ip link show` en cada nodo.

## Diagrama de topologia fisica

```
        TU RED LOCAL (192.168.100.0/24)
        Router internet: 192.168.100.1
                    |
                    | 192.168.100.254 (WAN / Gi0/0/1)
                    |
            +-------+-------+
            |  Router 4331  |
            |               |
            | Gi0/0/1: WAN  |  192.168.100.254/24 (tu red local)
            | Gi0/0/0: LAN  |  Trunk al switch
            |   .1  = mgmt  |  192.168.200.1/24  (VLAN 1)
            |   .10 = vlan10|  172.16.10.1/24
            |   .20 = vlan20|  172.16.20.1/24
            |   .100= dmz   |  172.16.100.1/24
            +-------+-------+
                    |
                    | Trunk (dot1Q: VLAN 1, 10, 20, 30, 100, ...)
                    |
  +-----------------+----------------------------------+
  |              Switch Catalyst                        |
  |              192.168.200.2                          |
  |                                                    |
  |  Port 1: Trunk  --> Router 4331                    |
  |  Port 2: Trunk  --> Node 1 NIC2 (pods/VLANs)      |
  |  Port 3: Trunk  --> Node 2 NIC2 (pods/VLANs)      |
  |  Port 4: Trunk  --> Node 3 NIC2 (pods/VLANs)      |
  |  Port 5: Access VLAN 1 --> Node 1 NIC1 (mgmt)     |
  |  Port 6: Access VLAN 1 --> Node 2 NIC1 (mgmt)     |
  |  Port 7: Access VLAN 1 --> Node 3 NIC1 (mgmt)     |
  |                                                    |
  +----------------------------------------------------+
```

## Redes y subnets

### Red local (tu LAN existente)

| Parametro | Valor |
|-----------|-------|
| Subnet | 192.168.100.0/24 |
| Gateway/Internet | 192.168.100.1 |
| Router 4331 WAN | 192.168.100.254 (estatica) |
| Proposito | Tu red, salida a internet |

### Red de management del lab (VLAN 1)

| Parametro | Valor |
|-----------|-------|
| VLAN ID | 1 (nativa, sin tag) |
| Subnet | 192.168.200.0/24 |
| Gateway | 192.168.200.1 (router 4331, lado interno) |
| Switch IP | 192.168.200.2 |
| Node 1 | 192.168.200.11 |
| Node 2 | 192.168.200.12 |
| Node 3 | 192.168.200.13 |
| Proposito | K3s cluster, SSH, API server, CoreDNS, etcd |

### VLANs de aplicacion (ejemplos)

| VLAN | ID | Subnet | Gateway | DHCP Range | Uso |
|------|----|--------|---------|------------|-----|
| DMZ | 100 | 172.16.100.0/24 | 172.16.100.1 | .100-.200 | Ingress controller |
| Backend | 10 | 172.16.10.0/24 | 172.16.10.1 | .100-.200 | API servers |
| Database | 20 | 172.16.20.0/24 | 172.16.20.1 | .100-.200 | PostgreSQL, Redis |
| Monitoring | 30 | 172.16.30.0/24 | 172.16.30.1 | .100-.200 | Prometheus, Grafana |

### Rangos reservados

| Rango | Uso | Notas |
|-------|-----|-------|
| 192.168.100.0/24 | Tu red local / WAN del router | No tocar, red existente |
| 192.168.200.0/24 | Management del lab / VLAN 1 | Red interna del laboratorio |
| 172.16.0.0/12 | VLANs de aplicacion | Espacio disponible para ~4000 VLANs /24 |
| 10.42.0.0/16 | K3s Pod CIDR (flannel) | Default de K3s, no modificar |
| 10.43.0.0/16 | K3s Service CIDR | Default de K3s, no modificar |

## Acceso desde tu red local (port-forwarding)

Los equipos internos (192.168.200.0/24) no son accesibles directamente desde tu red (192.168.100.0/24). El router 4331 actua como puerta de entrada con port-forwarding (NAT).

### Mapeo de puertos

| Desde tu red | Destino interno | Servicio |
|-------------|-----------------|----------|
| 192.168.100.254:2201 | 192.168.200.11:22 | SSH Node 1 |
| 192.168.100.254:2202 | 192.168.200.12:22 | SSH Node 2 |
| 192.168.100.254:2203 | 192.168.200.13:22 | SSH Node 3 |
| 192.168.100.254:2300 | 192.168.200.2:23 | Telnet Switch |
| 192.168.100.254:6443 | 192.168.200.11:6443 | K8s API Server |

### Ejemplo de uso desde tu maquina

```bash
# SSH a Node 1
ssh -p 2201 cesar@192.168.100.254

# SSH a Node 2
ssh -p 2202 cesar@192.168.100.254

# SSH a Node 3
ssh -p 2203 cesar@192.168.100.254

# Telnet al Switch
telnet 192.168.100.254 2300

# kubectl (ajustar kubeconfig con IP WAN del router y puerto 6443)
export KUBECONFIG=~/.kube/cisco-lab-config
kubectl get nodes
```

> **192.168.100.254** = la IP WAN del router 4331 en tu red local (IP estatica).

## Flujo de trafico

### Trafico intra-VLAN (misma VLAN)

```
Pod-A (VLAN 10)  -->  Switch (L2 switching)  -->  Pod-B (VLAN 10)
172.16.10.105         No pasa por el router       172.16.10.106
                      Permitido siempre
```

### Trafico inter-VLAN (diferentes VLANs)

```
Pod-A (VLAN 10)  -->  Switch  -->  Router 4331  -->  Switch  -->  Pod-B (VLAN 20)
172.16.10.105                      ACL Check                      172.16.20.105
                                   PERMIT/DENY
```

### Trafico externo (ingress)

```
Internet  -->  Router 4331  -->  Switch  -->  Ingress (VLAN 100)
                                                  |
                                              Router (ACL check)
                                                  |
                                              Switch  -->  Pod (VLAN 10)
```

### Trafico de management (K8s internals)

```
Pod eth0 (flannel)  -->  NIC1  -->  Switch VLAN 1  -->  NIC1  -->  Pod eth0
10.42.1.5                192.168.200.0/24 network                  10.42.2.3
                         Solo trafico K8s interno
                         (DNS, API, etcd, metrics)
```

### Trafico a internet desde los nodos/pods

```
Nodo/Pod  -->  192.168.200.1 (router interno)  -->  NAT  -->  192.168.100.1 (tu router)  -->  Internet
```

### DNS resolution + data flow

```
1. Pod-A (VLAN 10) necesita conectar a Pod-B service (VLAN 20)
   |
   +-- DNS query via eth0 (flannel):
   |   "postgres-vlan.database.svc.cluster.local" -> 172.16.20.105
   |
   +-- Data connection via net1 (VLAN):
       172.16.10.105:random -> 172.16.20.105:5432
       |
       +-- Pod routing: 172.16.0.0/12 via 172.16.10.1 dev net1
       +-- Sale por NIC2 (trunk) con tag VLAN 10
       +-- Switch lo envia al router (trunk)
       +-- Router: subinterfaz VLAN 10 inbound -> ACL check
       +-- Si permitido: router enruta a subinterfaz VLAN 20
       +-- Switch lo envia al nodo destino (trunk)
       +-- Pod-B recibe en net1 (VLAN 20)
```

## Configuracion de interfaces de los nodos

### Ubuntu 24.04 - Netplan (ejemplo Node 1)

```yaml
# /etc/netplan/00-installer-config.yaml
network:
  version: 2
  ethernets:
    # NIC1: Management (VLAN 1, untagged)
    enp1s0:
      addresses:
        - 192.168.200.11/24
      routes:
        - to: default
          via: 192.168.200.1
      nameservers:
        addresses:
          - 8.8.8.8
          - 8.8.4.4

    # NIC2: Trunk para VLANs (sin IP, Multus/macvlan la usa)
    enp2s0:
      dhcp4: false
      dhcp6: false
      link-local: []
```

> Importante: NIC2 debe estar UP pero sin IP asignada. Multus/macvlan creara subinterfaces (enp2s0.10, enp2s0.20, etc.) dinamicamente cuando los pods lo requieran.
> El gateway de los nodos es 192.168.200.1 (el router 4331), que a su vez sale a internet via 192.168.100.1 (tu router).

## Consideraciones de hardware

### Router 4331

- **Requisito**: IOS-XE 16.12+ para RESTCONF (versiones anteriores tienen ciphers TLS incompatibles con clientes modernos)
- **Dos interfaces principales**:
  - Gi0/0/0: Trunk hacia el switch (interno, 192.168.200.0/24 + VLANs)
  - Gi0/0/1: WAN hacia tu red local (192.168.100.0/24)
- **NAT**: Traduce trafico interno (192.168.200.0/24 y 172.16.0.0/12) hacia internet
- **Port-forwarding**: Permite acceso desde tu red a equipos internos
- **Rendimiento**: ~100 Mbps con servicios (ACLs + NAT + DHCP). Suficiente para lab.
- **Verificar al recibir**:
  ```
  show version                    # Version IOS-XE
  show ip http server status      # RESTCONF habilitado
  show running-config | include restconf
  ```

### Switch Catalyst

- **Acceso**: Telnet via port-forward del router (192.168.100.254:2300)
- **Acceso directo** (si estas en la red 200): telnet 192.168.200.2, password: 1234, enable: 0810
- **Configuracion**: Manual (no tiene RESTCONF)
- **Puertos trunk**: Deben permitir todas las VLANs
- **Puertos access**: VLAN 1 para management

### Ancho de banda

Todo el trafico inter-VLAN pasa por el router (router-on-a-stick). Esto significa:
- Trafico VLAN 10 -> VLAN 20: NIC2 -> Switch -> Router -> Switch -> NIC2
- El enlace Switch-Router es el cuello de botella
- Para un lab esto es aceptable
- En produccion se usaria un switch L3 o router con mayor throughput
