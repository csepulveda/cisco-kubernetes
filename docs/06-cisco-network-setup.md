# Configuracion de Red Cisco

## Switch Catalyst - Configuracion manual

### Datos de acceso

| Parametro | Valor |
|-----------|-------|
| IP | 192.168.200.2 |
| Acceso directo | Telnet 192.168.200.2 (desde la red interna) |
| Acceso remoto | Telnet 192.168.100.254:2300 (desde tu red, via port-forward) |
| Password | 1234 |
| Enable password | 0810 |

### Conectar al switch

```bash
# Desde la red interna (192.168.200.0/24)
telnet 192.168.200.2

# Desde tu red local (192.168.100.0/24) via port-forward del router
telnet 192.168.100.254 2300

# Password: 1234
# enable
# Password: 0810
```

### Configuracion de IP del switch

Primero cambiar la IP del switch de 192.168.100.5 a 192.168.200.2:

```
enable
configure terminal

! Cambiar IP de management del switch
interface vlan 1
 ip address 192.168.200.2 255.255.255.0
 no shutdown

! Gateway por defecto (el router 4331)
ip default-gateway 192.168.200.1

end
write memory
```

### Configuracion de puertos

```
enable
configure terminal

! === Puertos trunk para NIC2 de los nodos (trafico VLANs) ===

! Node 1 NIC2 - Trunk
interface GigabitEthernet0/1
 description Node1-NIC2-Trunk
 switchport mode trunk
 switchport trunk allowed vlan all
 switchport trunk native vlan 1
 spanning-tree portfast trunk
 no shutdown

! Node 2 NIC2 - Trunk
interface GigabitEthernet0/2
 description Node2-NIC2-Trunk
 switchport mode trunk
 switchport trunk allowed vlan all
 switchport trunk native vlan 1
 spanning-tree portfast trunk
 no shutdown

! Node 3 NIC2 - Trunk
interface GigabitEthernet0/3
 description Node3-NIC2-Trunk
 switchport mode trunk
 switchport trunk allowed vlan all
 switchport trunk native vlan 1
 spanning-tree portfast trunk
 no shutdown

! === Puertos access para NIC1 de los nodos (management) ===

! Node 1 NIC1 - Access VLAN 1
interface GigabitEthernet0/4
 description Node1-NIC1-Management
 switchport mode access
 switchport access vlan 1
 spanning-tree portfast
 no shutdown

! Node 2 NIC1 - Access VLAN 1
interface GigabitEthernet0/5
 description Node2-NIC1-Management
 switchport mode access
 switchport access vlan 1
 spanning-tree portfast
 no shutdown

! Node 3 NIC1 - Access VLAN 1
interface GigabitEthernet0/6
 description Node3-NIC1-Management
 switchport mode access
 switchport access vlan 1
 spanning-tree portfast
 no shutdown

! === Puerto trunk hacia el Router 4331 ===

interface GigabitEthernet0/24
 description Router4331-Trunk
 switchport mode trunk
 switchport trunk allowed vlan all
 switchport trunk native vlan 1
 no shutdown

end

! Guardar configuracion
write memory
```

> **Nota**: Los numeros de puerto (Gi0/1, Gi0/2, etc.) son de ejemplo. Ajustar segun el modelo de Catalyst y los puertos fisicos donde se conecte cada cable.

### Verificar configuracion

```
show interfaces trunk
show interfaces status
show vlan brief
show running-config interface Gi0/1
show ip interface vlan 1
```

### Output esperado de `show interfaces trunk`

```
Port        Mode         Encapsulation  Status        Native vlan
Gi0/1       on           802.1q         trunking      1
Gi0/2       on           802.1q         trunking      1
Gi0/3       on           802.1q         trunking      1
Gi0/24      on           802.1q         trunking      1
```

### Nota sobre VLANs en el switch

Las VLANs NO necesitan ser creadas manualmente en el switch. Cuando el router envia trafico tagueado con una VLAN nueva a traves del trunk, el switch la transporta automaticamente siempre que el trunk permita todas las VLANs (`switchport trunk allowed vlan all`).

Sin embargo, si prefieres crearlas explicitamente:

```
configure terminal
vlan 10
 name Backend
vlan 20
 name Database
vlan 30
 name Monitoring
vlan 100
 name DMZ
end
write memory
```

---

## Router 4331 - Configuracion base manual

### Prerequisitos

1. **Verificar version IOS-XE** (necesita 16.12+):
   ```
   show version
   ```

2. **Verificar si RESTCONF esta disponible**:
   ```
   show platform software yang-management process
   ```

### Habilitar RESTCONF

```
enable
configure terminal

! Habilitar HTTPS server (requerido para RESTCONF)
ip http secure-server
ip http authentication local

! Crear usuario para RESTCONF
username admin privilege 15 secret 0 TU_PASSWORD_SEGURA

! Habilitar RESTCONF
restconf

! Habilitar NETCONF (opcional, pero util para debugging)
netconf-yang

end
write memory
```

### Verificar RESTCONF

```
show platform software yang-management process
```

Output esperado:
```
confd            : Running
nesd             : Running
syncfd           : Running
ncsshd           : Running
dmiauthd         : Running
nginx            : Running
ndbmand          : Running
pubd             : Running
```

### Configuracion base de interfaces y NAT

```
configure terminal

! =====================================================
! INTERFAZ WAN - Conexion a tu red local / internet
! =====================================================
interface GigabitEthernet0/0/1
 description WAN-Tu-Red-Local
 ip address 192.168.100.254 255.255.255.0
 ! O usar DHCP: ip address dhcp
 ip nat outside
 no shutdown

! Ruta por defecto hacia tu router de internet
ip route 0.0.0.0 0.0.0.0 192.168.100.1

! =====================================================
! INTERFAZ LAN - Trunk hacia el switch Catalyst
! =====================================================
interface GigabitEthernet0/0/0
 description Trunk-to-Catalyst-Switch
 no ip address
 no shutdown

! Subinterfaz para management / VLAN 1 (nativa)
interface GigabitEthernet0/0/0.1
 description Management-VLAN1
 encapsulation dot1Q 1 native
 ip address 192.168.200.1 255.255.255.0
 ip nat inside

! =====================================================
! NAT - Salida a internet para toda la red interna
! =====================================================

! ACL para NAT (permitir redes internas hacia internet)
ip access-list extended NAT_ACL
 permit ip 192.168.200.0 0.0.0.255 any
 permit ip 172.16.0.0 0.0.15.255 any

! NAT overload (PAT)
ip nat inside source list NAT_ACL interface GigabitEthernet0/0/1 overload

! =====================================================
! PORT FORWARDING - Acceso desde tu red a equipos internos
! =====================================================

! SSH a Node 1 (tu-red:2201 -> 192.168.200.11:22)
ip nat inside source static tcp 192.168.200.11 22 interface GigabitEthernet0/0/1 2201

! SSH a Node 2 (tu-red:2202 -> 192.168.200.12:22)
ip nat inside source static tcp 192.168.200.12 22 interface GigabitEthernet0/0/1 2202

! SSH a Node 3 (tu-red:2203 -> 192.168.200.13:22)
ip nat inside source static tcp 192.168.200.13 22 interface GigabitEthernet0/0/1 2203

! Telnet al Switch (tu-red:2300 -> 192.168.200.2:23)
ip nat inside source static tcp 192.168.200.2 23 interface GigabitEthernet0/0/1 2300

! K8s API Server (tu-red:6443 -> 192.168.200.11:6443)
ip nat inside source static tcp 192.168.200.11 6443 interface GigabitEthernet0/0/1 6443

! =====================================================
! DNS forwarding
! =====================================================
ip dns server
ip name-server 8.8.8.8
ip name-server 8.8.4.4

end
write memory
```

### Probar RESTCONF desde tu maquina

```bash
# Via la IP WAN del router (desde tu red local)
curl -k -u admin:TU_PASSWORD_SEGURA \
  https://192.168.100.254:443/restconf/data/ietf-interfaces:interfaces \
  -H "Accept: application/yang-data+json"

# O desde un nodo interno (via IP management)
curl -k -u admin:TU_PASSWORD_SEGURA \
  https://192.168.200.1:443/restconf/data/ietf-interfaces:interfaces \
  -H "Accept: application/yang-data+json"
```

> **Nota**: El operador de K8s usara la IP interna (192.168.200.1) para conectarse al router via RESTCONF, ya que corre dentro del cluster.

### Lo que el operador configurara automaticamente

Cuando se cree un CRD `CiscoVLAN` con vlanId: 10, el operador via RESTCONF creara:

```
! Subinterfaz (via RESTCONF PUT)
interface GigabitEthernet0/0/0.10
 encapsulation dot1Q 10
 ip address 172.16.10.1 255.255.255.0
 ip nat inside
 ip access-group VLAN10_ACL in

! Pool DHCP (via RESTCONF PUT)
ip dhcp pool VLAN10_POOL
 network 172.16.10.0 255.255.255.0
 default-router 172.16.10.1
 dns-server 172.16.10.1
 lease 0 12

! ACL base (via RESTCONF PUT)
ip access-list extended VLAN10_ACL
 10 permit ip 172.16.10.0 0.0.0.255 172.16.10.0 0.0.0.255
 200 deny ip 172.16.10.0 0.0.0.255 172.16.20.0 0.0.0.255
 1000 permit ip any any
```

Y actualizara la NAT ACL para incluir la nueva subnet (si no esta ya cubierta por `172.16.0.0 0.0.15.255`):
```
! La regla existente ya cubre 172.16.0.0/12, no necesita actualizacion
ip access-list extended NAT_ACL
 permit ip 192.168.200.0 0.0.0.255 any
 permit ip 172.16.0.0 0.0.15.255 any    ! Cubre todas las VLANs 172.16.x.x
```

Tambien agregara `ip nat inside` a cada subinterfaz VLAN para que los pods puedan salir a internet.

---

## Verificacion de la configuracion completa

### En el switch

```
! Ver VLANs activas
show vlan brief

! Ver puertos trunk
show interfaces trunk

! Ver MAC addresses por VLAN
show mac address-table vlan 10

! Verificar IP de management
show ip interface vlan 1
```

### En el router

```
! Ver interfaces
show ip interface brief

! Output esperado:
! Interface                  IP-Address      Status  Protocol
! GigabitEthernet0/0/0       unassigned      up      up
! GigabitEthernet0/0/0.1     192.168.200.1   up      up
! GigabitEthernet0/0/0.10    172.16.10.1     up      up
! GigabitEthernet0/0/0.20    172.16.20.1     up      up
! GigabitEthernet0/0/1       192.168.100.254  up      up

! Ver pools DHCP
show ip dhcp pool

! Ver leases DHCP activos
show ip dhcp binding

! Ver ACLs
show access-lists

! Ver ACL hits (para debugging)
show ip access-lists VLAN10_ACL

! Ver tabla de routing
show ip route

! Ver NAT translations
show ip nat translations

! Ver port-forwarding activo
show ip nat translations | include inside global

! Ver RESTCONF status
show platform software yang-management process
```

### Desde tu maquina (red local)

```bash
# Verificar conectividad al router
ping 192.168.100.254

# SSH a Node 1 via port-forward
ssh -p 2201 cesar@192.168.100.254

# kubectl via port-forward
# En ~/.kube/cisco-lab-config, el server debe ser:
# server: https://192.168.100.254:6443
kubectl --kubeconfig ~/.kube/cisco-lab-config get nodes
```

### Desde un nodo (red interna)

```bash
# Verificar gateway
ping 192.168.200.1

# Verificar salida a internet
ping 8.8.8.8

# Verificar DNS
nslookup google.com

# Verificar RESTCONF del router
curl -k https://192.168.200.1:443/restconf
```

---

## Diagrama de interfaces del router

```
Router 4331
+-------------------------------------------------------------+
|                                                               |
| Gi0/0/1 (WAN)  192.168.100.254/24  --> Tu red / Internet     |
|   ip nat outside                                              |
|                                                               |
| Gi0/0/0 (LAN trunk, no IP)                                   |
|   |                                                           |
|   +-- Gi0/0/0.1   192.168.200.1/24  (VLAN 1 mgmt) nat inside|
|   +-- Gi0/0/0.10  172.16.10.1/24   (VLAN 10)     nat inside |
|   +-- Gi0/0/0.20  172.16.20.1/24   (VLAN 20)     nat inside |
|   +-- Gi0/0/0.30  172.16.30.1/24   (VLAN 30)     nat inside |
|   +-- Gi0/0/0.100 172.16.100.1/24  (VLAN 100 DMZ) nat inside|
|                                                               |
| Port-forwarding (NAT inside source static):                  |
|   :2201  -> 192.168.200.11:22    (SSH Node 1)                |
|   :2202  -> 192.168.200.12:22    (SSH Node 2)                |
|   :2203  -> 192.168.200.13:22    (SSH Node 3)                |
|   :2300  -> 192.168.200.2:23     (Telnet Switch)             |
|   :6443  -> 192.168.200.11:6443  (K8s API)                   |
|                                                               |
+-------------------------------------------------------------+
```

---

## Seguridad

### Credenciales

- El password de RESTCONF del router se almacena en un Kubernetes Secret
- No hardcodear passwords en ningun archivo de configuracion
- Considerar rotacion periodica de credenciales

### HTTPS

- RESTCONF usa HTTPS (puerto 443)
- El router genera un certificado auto-firmado por defecto
- El operador debe aceptar certificados auto-firmados (TLS skip verify) para el lab
- En produccion: usar CA propia

### Acceso al switch

- El switch usa Telnet (no seguro) - aceptable para lab
- En produccion: habilitar SSH en el switch y deshabilitar Telnet
- Las credenciales del switch NO se almacenan en K8s (config manual)

### Firewall / ACL en la WAN

Opcionalmente, puedes agregar una ACL en la interfaz WAN del router para limitar que solo tu red pueda acceder a los port-forwards:

```
ip access-list extended WAN_ACL
 permit tcp 192.168.100.0 0.0.0.255 any eq 2201
 permit tcp 192.168.100.0 0.0.0.255 any eq 2202
 permit tcp 192.168.100.0 0.0.0.255 any eq 2203
 permit tcp 192.168.100.0 0.0.0.255 any eq 2300
 permit tcp 192.168.100.0 0.0.0.255 any eq 6443
 permit tcp 192.168.100.0 0.0.0.255 any eq 443
 deny ip any any

interface GigabitEthernet0/0/1
 ip access-group WAN_ACL in
```
