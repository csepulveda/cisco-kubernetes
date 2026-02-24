/*
vlan-route: CNI meta plugin that adds a route for 172.16.0.0/12 via the VLAN gateway.

Problem: With macvlan + DHCP + sbr, the sbr plugin moves the VLAN default route
to a source-based routing table. This means only traffic FROM the VLAN IP goes
through the VLAN gateway. Traffic TO other VLANs (e.g., 172.16.20.x) uses the
Flannel default route, bypassing router ACLs.

Solution: After sbr runs, this plugin adds a specific route for 172.16.0.0/12
via the VLAN gateway to the main routing table. This ensures cross-VLAN traffic
goes through the VLAN interface → router → ACL enforcement.

Plugin chain: macvlan+dhcp → sbr → vlan-route

Resulting routing:
  Main table:  default via 10.42.x.1 dev eth0         (Flannel — K8s internal)
               172.16.0.0/12 via 172.16.X.1 dev net1   (VLANs — through router)
  Table 100:   default via 172.16.X.1 dev net1          (source-based, from sbr)
  Rule:        from 172.16.X.Y lookup 100
*/
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
)

const vlanSupernetCIDR = "172.16.0.0/12"

type netConf struct {
	PrevResult json.RawMessage `json:"prevResult,omitempty"`
}

type ipConfig struct {
	Gateway string `json:"gateway"`
}

type cniResult struct {
	IPs []ipConfig `json:"ips"`
}

func main() {
	switch os.Getenv("CNI_COMMAND") {
	case "ADD":
		handleAdd()
	case "DEL", "CHECK":
		// Consume stdin to avoid broken pipe, exit success
		var raw json.RawMessage
		json.NewDecoder(os.Stdin).Decode(&raw)
	case "VERSION":
		fmt.Print(`{"cniVersion":"0.3.1","supportedVersions":["0.3.0","0.3.1","0.4.0","1.0.0"]}`)
	}
}

func handleAdd() {
	var conf netConf
	if err := json.NewDecoder(os.Stdin).Decode(&conf); err != nil {
		exitErr("failed to parse config: " + err.Error())
	}
	if conf.PrevResult == nil {
		exitErr("missing prevResult")
	}

	// Extract gateway from prevResult
	var result cniResult
	json.Unmarshal(conf.PrevResult, &result)

	var gateway string
	for _, ip := range result.IPs {
		if ip.Gateway != "" {
			gateway = ip.Gateway
			break
		}
	}

	// Add route for VLAN supernet via the VLAN gateway in the pod's netns.
	// We must specify "dev <ifname>" and "onlink" because sbr moved the subnet route
	// to table 100, so the gateway is not directly reachable from the main table.
	// "onlink" tells the kernel the gateway is directly attached to the link.
	netns := os.Getenv("CNI_NETNS")
	ifname := os.Getenv("CNI_IFNAME")
	if gateway != "" && netns != "" && ifname != "" {
		out, err := exec.Command("nsenter", "--net="+netns, "--",
			"ip", "route", "add", vlanSupernetCIDR, "via", gateway, "dev", ifname, "onlink").CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "vlan-route: ip route add failed: %s: %s\n", err, string(out))
		}
	}

	// Pass through prevResult unchanged
	os.Stdout.Write(conf.PrevResult)
}

func exitErr(msg string) {
	fmt.Fprintf(os.Stderr, `{"cniVersion":"0.3.1","code":100,"msg":"%s"}`, msg)
	os.Exit(1)
}
