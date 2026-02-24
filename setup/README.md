# Setup del Laboratorio

Orden de ejecucion:

1. **01-router-4331-base.conf** - Configuracion base del router (copiar y pegar en consola)
2. **02-switch-catalyst.conf** - Configuracion del switch (copiar y pegar via telnet)
3. **netplan/node-X.yaml** - Copiar en cada nodo como `/etc/netplan/00-installer-config.yaml`
4. **03-prepare-nodes.sh** - Ejecutar en los 3 nodos (prerequisitos)
5. **04-k3s-node1-init.sh** - Ejecutar SOLO en node-1 (init cluster)
6. **05-k3s-node2-join.sh** - Ejecutar SOLO en node-2 (join cluster)
7. **06-k3s-node3-join.sh** - Ejecutar SOLO en node-3 (join cluster)
8. **07-multus-install.sh** - Ejecutar desde cualquier nodo (instalar Multus CNI)
9. **08-verify.sh** - Ejecutar para verificar que todo esta correcto

## Prerequisitos

- Ubuntu 24.04 LTS Server instalado en los 3 mini PCs
- Cables de red conectados segun la topologia:
  - NIC1 de cada nodo -> puerto access del switch (VLAN 1)
  - NIC2 de cada nodo -> puerto trunk del switch
  - Router Gi0/0/0 -> puerto trunk del switch
  - Router Gi0/0/1 -> tu red local (192.168.100.0/24)

## Credenciales

| Equipo | Usuario | Password | Acceso |
|--------|---------|----------|--------|
| Router 4331 | admin | Cisco4331Lab! | RESTCONF / SSH / Console |
| Switch Catalyst | - | 1234 (telnet) / 0810 (enable) | Telnet |
| Node 1 | cesar | 1234 | SSH |
| Node 2 | cesar | 1234 | SSH |
| Node 3 | cesar | 1234 | SSH |

## IPs

| Equipo | IP Management | IP WAN |
|--------|---------------|--------|
| Router 4331 (LAN) | 192.168.200.1 | 192.168.100.254 |
| Switch Catalyst | 192.168.200.2 | - |
| Node 1 | 192.168.200.11 | - |
| Node 2 | 192.168.200.12 | - |
| Node 3 | 192.168.200.13 | - |
