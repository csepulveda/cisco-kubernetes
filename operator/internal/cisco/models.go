/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cisco

import (
	"fmt"
	"strconv"
	"strings"
)

// SubinterfaceConfig represents a router subinterface for a VLAN.
// Maps to ietf-interfaces:interface YANG model.
type SubinterfaceConfig struct {
	Name       string // e.g., "GigabitEthernet0/0/0.10"
	VLANId     int    // 802.1Q VLAN ID
	IPAddress  string // Gateway IP
	SubnetMask string // e.g., "255.255.255.0"
}

// DHCPPoolConfig represents a DHCP pool on the router.
// Maps to Cisco-IOS-XE-dhcp:pool YANG model.
type DHCPPoolConfig struct {
	PoolName      string // e.g., "VLAN10_POOL"
	Network       string // e.g., "172.16.10.0"
	Mask          string // e.g., "255.255.255.0"
	DefaultRouter string // Gateway IP
	DNSServer     string // DNS server IP
	LeaseHours    int    // DHCP lease duration
}

// SubnetToWildcard converts a subnet mask (e.g. "255.255.255.0") to a
// wildcard mask (e.g. "0.0.0.255") used by Cisco ACLs.
func SubnetToWildcard(mask string) string {
	octets := strings.Split(mask, ".")
	if len(octets) != 4 {
		return "0.0.0.255"
	}
	wild := make([]string, 4)
	for i, o := range octets {
		v, err := strconv.Atoi(o)
		if err != nil {
			return "0.0.0.255"
		}
		wild[i] = fmt.Sprintf("%d", 255-v)
	}
	return strings.Join(wild, ".")
}

// ACLEntry represents a single ACL rule.
type ACLEntry struct {
	Sequence    int
	Action      string // "permit" or "deny"
	Protocol    string // "tcp", "udp", "icmp", "ip"
	SourceIP    string
	SourceMask  string // Wildcard mask
	DestIP      string
	DestMask    string // Wildcard mask
	DestPort    int    // 0 means no port filter
	Established bool   // For return traffic rules
}

// ACLConfig represents an extended ACL on the router.
// Maps to Cisco-IOS-XE-acl:extended YANG model.
type ACLConfig struct {
	Name    string     // e.g., "VLAN10_ACL"
	Entries []ACLEntry // Ordered list of ACL entries
}
