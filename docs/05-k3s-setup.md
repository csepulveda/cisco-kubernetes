# Guia de Instalacion de K3s

## Prerequisitos

### Hardware

| Nodo | CPU | RAM | NIC interna (mgmt/flannel) | NIC externa (trunk/VLANs) | IP Management |
|------|-----|-----|----------------------------|---------------------------|---------------|
| node-1 (init server) | 8 vCPU | 32 GB | enp1s0 | enp2s0 | 192.168.200.11 |
| node-2 (server) | 8 vCPU | 24 GB | enp1s0 | enp2s0 | 192.168.200.12 |
| node-3 (server) | 4 vCPU | 16 GB | enp1s0f0 (Realtek 1G) | enp2s0 (2.5G M.2) | 192.168.200.13 |

> **Convencion**: NIC interna (onboard) = management/flannel. NIC externa (PCIe/M.2) = trunk/VLANs.
> Verificar nombres con `ip link show` despues de instalar Ubuntu. Actualizar los scripts y netplan con los nombres correctos.

### Software

- Ubuntu 24.04 LTS Server (instalacion minima)
- Acceso SSH a los 3 nodos (via port-forward del router: puertos 2201, 2202, 2203)
- Acceso a internet desde los nodos (via router 4331 -> 192.168.100.1)

---

## Paso 1: Instalar Ubuntu 24.04 en los 3 nodos

Instalar Ubuntu Server 24.04 LTS en cada mini PC. Durante la instalacion:
- Seleccionar instalacion minima
- Configurar NIC1 con IP estatica (ver tabla arriba)
- No configurar NIC2 durante la instalacion (se configura despues)

> **Nota**: Para la instalacion inicial necesitas acceso fisico (monitor + teclado) o una red temporal. Una vez configurados el router y los port-forwards, puedes acceder via SSH remoto.

---

## Paso 2: Configuracion de red en cada nodo

### Identificar las interfaces

```bash
ip link show
```

Buscar las dos interfaces fisicas (no lo, no veth). Tipicamente seran `enp1s0` y `enp2s0` o similar.

### Configurar Netplan

Editar `/etc/netplan/00-installer-config.yaml` en cada nodo:

#### Node 1 (192.168.200.11)

```yaml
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

    # NIC2: Trunk para VLANs (sin IP, usada por Multus)
    enp2s0:
      dhcp4: false
      dhcp6: false
      link-local: []
```

#### Node 2 (192.168.200.12)

Mismo archivo pero con `192.168.200.12/24` en enp1s0.

#### Node 3 (192.168.200.13)

Mismo archivo pero con `192.168.200.13/24` en enp1s0.

### Aplicar

```bash
sudo netplan apply
```

### Verificar

```bash
# NIC1 con IP
ip addr show enp1s0

# NIC2 UP sin IP
ip addr show enp2s0

# NIC2 debe estar UP
sudo ip link set enp2s0 up

# Gateway accesible
ping -c 3 192.168.200.1

# Internet funciona (via router 4331 -> tu router 192.168.100.1)
ping -c 3 8.8.8.8
```

---

## Paso 3: Preparar los nodos

Ejecutar en los 3 nodos:

```bash
# Actualizar sistema
sudo apt update && sudo apt upgrade -y

# Instalar dependencias
sudo apt install -y curl open-iscsi nfs-common

# Deshabilitar swap (requerido por Kubernetes)
sudo swapoff -a
sudo sed -i '/ swap / s/^\(.*\)$/#\1/g' /etc/fstab

# Cargar modulos de kernel necesarios
cat <<EOF | sudo tee /etc/modules-load.d/k8s.conf
br_netfilter
overlay
8021q
EOF

sudo modprobe br_netfilter
sudo modprobe overlay
sudo modprobe 8021q

# Configurar sysctl
cat <<EOF | sudo tee /etc/sysctl.d/k8s.conf
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
EOF

sudo sysctl --system

# Verificar que NIC2 esta UP
sudo ip link set enp2s0 up
```

> **Importante**: El modulo `8021q` es necesario para que macvlan pueda crear subinterfaces VLAN en NIC2.

---

## Paso 4: Instalar K3s - Node 1 (init server)

```bash
# Instalar K3s como primer server (con embedded etcd para HA)
curl -sfL https://get.k3s.io | K3S_TOKEN=mi-token-secreto sh -s - server \
  --cluster-init \
  --node-name node-1 \
  --tls-san 192.168.200.11 \
  --tls-san 192.168.200.12 \
  --tls-san 192.168.200.13 \
  --tls-san 192.168.100.254 \
  --bind-address 192.168.200.11 \
  --advertise-address 192.168.200.11 \
  --node-ip 192.168.200.11 \
  --flannel-iface enp1s0 \
  --write-kubeconfig-mode 644
```

### Parametros explicados

| Parametro | Proposito |
|-----------|-----------|
| `--cluster-init` | Inicializa cluster HA con embedded etcd |
| `--node-name` | Nombre del nodo en K8s |
| `--tls-san 192.168.200.x` | IPs internas que acepta el certificado del API server |
| `--tls-san 192.168.100.254` | IP WAN del router (para kubectl desde tu red via port-forward) |
| `--bind-address` | IP donde escucha el API server |
| `--advertise-address` | IP que anuncia a otros nodos |
| `--node-ip` | IP del nodo para comunicacion interna |
| `--flannel-iface enp1s0` | **Critico**: Flannel usa NIC1 (management), NO NIC2 |
| `--write-kubeconfig-mode 644` | Permisos del kubeconfig para uso sin sudo |
| `K3S_TOKEN` | Token compartido para unir nodos al cluster |

### Verificar

```bash
# Esperar a que node-1 este Ready
kubectl get nodes

# Verificar pods del sistema
kubectl get pods -n kube-system
```

---

## Paso 5: Instalar K3s - Node 2 y Node 3

### Node 2

```bash
curl -sfL https://get.k3s.io | K3S_TOKEN=mi-token-secreto sh -s - server \
  --server https://192.168.200.11:6443 \
  --node-name node-2 \
  --tls-san 192.168.200.11 \
  --tls-san 192.168.200.12 \
  --tls-san 192.168.200.13 \
  --tls-san 192.168.100.254 \
  --bind-address 192.168.200.12 \
  --advertise-address 192.168.200.12 \
  --node-ip 192.168.200.12 \
  --flannel-iface enp1s0 \
  --write-kubeconfig-mode 644
```

### Node 3

```bash
curl -sfL https://get.k3s.io | K3S_TOKEN=mi-token-secreto sh -s - server \
  --server https://192.168.200.11:6443 \
  --node-name node-3 \
  --tls-san 192.168.200.11 \
  --tls-san 192.168.200.12 \
  --tls-san 192.168.200.13 \
  --tls-san 192.168.100.254 \
  --bind-address 192.168.200.13 \
  --advertise-address 192.168.200.13 \
  --node-ip 192.168.200.13 \
  --flannel-iface enp1s0 \
  --write-kubeconfig-mode 644
```

### Verificar cluster completo

```bash
kubectl get nodes -o wide

# Esperado:
# NAME     STATUS   ROLES                       AGE   VERSION   INTERNAL-IP
# node-1   Ready    control-plane,etcd,master   5m    v1.xx     192.168.200.11
# node-2   Ready    control-plane,etcd,master   3m    v1.xx     192.168.200.12
# node-3   Ready    control-plane,etcd,master   1m    v1.xx     192.168.200.13
```

---

## Paso 6: Instalar Multus CNI

Multus permite que los pods tengan multiples interfaces de red.

### Symlink CNI (requerido en K3s)

K3s guarda la configuracion CNI en `/var/lib/rancher/k3s/agent/etc/cni/net.d/` pero Multus la busca en `/etc/cni/net.d/`. Sin este symlink, Multus falla con `failed to find the primary CNI plugin`.

Ejecutar en los 3 nodos:

```bash
sudo mkdir -p /etc/cni
sudo rm -rf /etc/cni/net.d
sudo ln -sfn /var/lib/rancher/k3s/agent/etc/cni/net.d /etc/cni/net.d
```

> **Nota**: Si ejecutaste `03-prepare-nodes.sh`, el symlink ya fue creado automaticamente.

### Instalar Multus

```bash
# Instalar Multus como DaemonSet
kubectl apply -f https://raw.githubusercontent.com/k8snetworkplumbingwg/multus-cni/master/deployments/multus-daemonset-thick.yml

# Verificar que Multus esta corriendo en todos los nodos
kubectl get pods -n kube-system -l app=multus

# Esperado: 3 pods Running (uno por nodo)
```

### Instalar DHCP daemon para macvlan

Los pods que usan macvlan con IPAM tipo DHCP necesitan un daemon DHCP en cada nodo:

```bash
# Descargar el plugin DHCP de CNI
# Esto puede variar segun la version de CNI plugins
# Verificar si ya esta incluido con K3s
ls /opt/cni/bin/dhcp

# Si no existe, instalar CNI plugins
CNI_VERSION="v1.4.0"
sudo mkdir -p /opt/cni/bin
curl -L "https://github.com/containernetworking/plugins/releases/download/${CNI_VERSION}/cni-plugins-linux-amd64-${CNI_VERSION}.tgz" | sudo tar -C /opt/cni/bin -xz

# Crear servicio systemd para el DHCP daemon
cat <<EOF | sudo tee /etc/systemd/system/cni-dhcp.service
[Unit]
Description=CNI DHCP daemon
After=network.target

[Service]
ExecStart=/opt/cni/bin/dhcp daemon
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now cni-dhcp
sudo systemctl status cni-dhcp
```

> **Ejecutar en los 3 nodos**. El DHCP daemon es necesario para que macvlan pueda solicitar IPs al DHCP del router.

---

## Paso 7: Verificar Multus

Crear un NetworkAttachmentDefinition de prueba:

```yaml
# test-nad.yaml
apiVersion: k8s.cni.cncf.io/v1
kind: NetworkAttachmentDefinition
metadata:
  name: test-macvlan
  namespace: default
spec:
  config: |
    {
      "cniVersion": "0.3.1",
      "type": "macvlan",
      "master": "enp2s0",
      "mode": "bridge",
      "ipam": {
        "type": "static",
        "addresses": [
          { "address": "172.16.99.10/24" }
        ]
      }
    }
```

```bash
kubectl apply -f test-nad.yaml

# Crear pod de prueba
kubectl run test-multus --image=nicolaka/netshoot --restart=Never \
  --overrides='{
    "metadata": {
      "annotations": {
        "k8s.v1.cni.cncf.io/networks": "test-macvlan"
      }
    }
  }' -- sleep 3600

# Verificar que tiene dos interfaces
kubectl exec test-multus -- ip addr show

# Esperado:
# eth0: IP flannel (10.42.x.x)
# net1: IP 172.16.99.10/24

# Limpiar
kubectl delete pod test-multus
kubectl delete net-attach-def test-macvlan
```

---

## Paso 8: Acceso al cluster desde tu red local

Para administrar el cluster desde tu maquina (en 192.168.100.0/24):

```bash
# En node-1, copiar kubeconfig
cat /etc/rancher/k3s/k3s.yaml

# En tu maquina local, guardar como ~/.kube/cisco-lab-config
# Reemplazar 127.0.0.1 por la IP WAN del router
scp -P 2201 cesar@192.168.100.254:/etc/rancher/k3s/k3s.yaml ~/.kube/cisco-lab-config

# Editar el server URL para apuntar a la IP WAN del router
# Cambiar: server: https://127.0.0.1:6443
# Por:     server: https://192.168.100.254:6443
sed -i 's/127.0.0.1/192.168.100.254/g' ~/.kube/cisco-lab-config

# Verificar
kubectl --kubeconfig ~/.kube/cisco-lab-config get nodes

# O exportar como default
export KUBECONFIG=~/.kube/cisco-lab-config
kubectl get nodes
```

> **Nota**: El port-forward 6443 en el router redirige al API server en node-1 (192.168.200.11:6443). El `--tls-san 192.168.100.254` que configuramos en K3s asegura que el certificado sea valido para esta IP.

---

## Resumen de puertos y servicios

| Servicio | Puerto | Protocolo | Nodos | Red |
|----------|--------|-----------|-------|-----|
| K3s API Server | 6443 | TCP | Todos | 192.168.200.0/24 |
| etcd | 2379-2380 | TCP | Todos | 192.168.200.0/24 |
| Flannel VXLAN | 8472 | UDP | Todos | 192.168.200.0/24 |
| Kubelet | 10250 | TCP | Todos | 192.168.200.0/24 |
| Metrics server | 10251 | TCP | Todos | 192.168.200.0/24 |

Todos estos puertos operan sobre NIC1 (management, 192.168.200.0/24).

---

## Troubleshooting

### K3s no arranca

```bash
sudo journalctl -u k3s -f
```

### Nodo no se une al cluster

```bash
# Verificar token
cat /var/lib/rancher/k3s/server/token

# Verificar conectividad al API server
curl -k https://192.168.200.11:6443

# Verificar que el gateway responde
ping 192.168.200.1
```

### No hay internet desde los nodos

```bash
# Verificar gateway
ping 192.168.200.1

# Si el gateway responde pero no hay internet:
# Verificar NAT en el router:
# show ip nat translations
# show ip nat statistics

# Verificar ruta por defecto en el router:
# show ip route | include 0.0.0.0
```

### Multus no funciona

```bash
# Logs de Multus
kubectl logs -n kube-system -l app=multus

# Verificar que el CNI config esta correcto
ls /etc/cni/net.d/
# Debe haber un archivo 00-multus.conf
```

### NIC2 no crea subinterfaces VLAN

```bash
# Verificar modulo 8021q
lsmod | grep 8021q

# Verificar que la interfaz esta UP
ip link show enp2s0
```
