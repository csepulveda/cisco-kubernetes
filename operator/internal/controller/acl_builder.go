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

package controller

import (
	"fmt"
	"net"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
	"github.com/cesarsepulveda/cisco-restconf-operator/internal/cisco"
)

// BuildACLForVLAN constructs a complete ACL for a given VLAN, considering all
// active VLANs and VLANPolicies. The ACL structure is:
//
//  1. permit rules from VLANPolicies where this VLAN is SOURCE
//  2. permit established rules from VLANPolicies where this VLAN is DESTINATION
//  3. permit intra-VLAN traffic
//  4. deny inter-VLAN traffic (one entry per other active VLAN)
//  5. permit ip any any (internet/default) at seq 1000
func BuildACLForVLAN(
	vlan ciscov1alpha1.CiscoVLAN,
	allVLANs []ciscov1alpha1.CiscoVLAN,
	policies []ciscov1alpha1.VLANPolicy,
) cisco.ACLConfig {
	aclName := fmt.Sprintf("VLAN%d_ACL", vlan.Spec.VLANId)
	thisNet, thisWild := vlanNetworkAndWildcard(vlan)

	var entries []cisco.ACLEntry
	seq := 10

	// 1. Permit rules from policies where this VLAN is source
	for i := range policies {
		policy := &policies[i]
		if policy.Spec.Source != vlan.Name {
			continue
		}
		dstVLAN := findVLANByName(allVLANs, policy.Spec.Destination)
		if dstVLAN == nil {
			continue
		}
		dstNet, dstWild := vlanNetworkAndWildcard(*dstVLAN)

		for _, rule := range policy.Spec.Rules {
			if rule.Protocol == "icmp" {
				entries = append(entries, cisco.ACLEntry{
					Sequence:   seq,
					Action:     "permit",
					Protocol:   "icmp",
					SourceIP:   thisNet,
					SourceMask: thisWild,
					DestIP:     dstNet,
					DestMask:   dstWild,
				})
				seq += 10
			} else {
				for _, port := range rule.Ports {
					entries = append(entries, cisco.ACLEntry{
						Sequence:   seq,
						Action:     "permit",
						Protocol:   rule.Protocol,
						SourceIP:   thisNet,
						SourceMask: thisWild,
						DestIP:     dstNet,
						DestMask:   dstWild,
						DestPort:   port,
					})
					seq += 10
				}
			}
		}
	}

	// 2. Permit established/return rules from policies where this VLAN is destination
	for i := range policies {
		policy := &policies[i]
		if policy.Spec.Destination != vlan.Name {
			continue
		}
		srcVLAN := findVLANByName(allVLANs, policy.Spec.Source)
		if srcVLAN == nil {
			continue
		}
		srcNet, srcWild := vlanNetworkAndWildcard(*srcVLAN)

		for _, rule := range policy.Spec.Rules {
			if rule.Protocol == "icmp" {
				// ICMP is bidirectional — permit return ICMP
				entries = append(entries, cisco.ACLEntry{
					Sequence:   seq,
					Action:     "permit",
					Protocol:   "icmp",
					SourceIP:   thisNet,
					SourceMask: thisWild,
					DestIP:     srcNet,
					DestMask:   srcWild,
				})
				seq += 10
			} else {
				// TCP/UDP established return traffic
				entries = append(entries, cisco.ACLEntry{
					Sequence:    seq,
					Action:      "permit",
					Protocol:    rule.Protocol,
					SourceIP:    thisNet,
					SourceMask:  thisWild,
					DestIP:      srcNet,
					DestMask:    srcWild,
					Established: true,
				})
				seq += 10
			}
		}
	}

	// 3. Permit intra-VLAN traffic
	entries = append(entries, cisco.ACLEntry{
		Sequence:   seq,
		Action:     "permit",
		Protocol:   "ip",
		SourceIP:   thisNet,
		SourceMask: thisWild,
		DestIP:     thisNet,
		DestMask:   thisWild,
	})
	seq += 10

	// 4. Deny inter-VLAN traffic (one per other active VLAN)
	for i := range allVLANs {
		other := &allVLANs[i]
		if other.Name == vlan.Name {
			continue
		}
		otherNet, otherWild := vlanNetworkAndWildcard(*other)
		entries = append(entries, cisco.ACLEntry{
			Sequence:   seq,
			Action:     "deny",
			Protocol:   "ip",
			SourceIP:   thisNet,
			SourceMask: thisWild,
			DestIP:     otherNet,
			DestMask:   otherWild,
		})
		seq += 10
	}

	// 5. Permit any any (internet/default)
	entries = append(entries, cisco.ACLEntry{
		Sequence: 1000,
		Action:   "permit",
		Protocol: "ip",
		SourceIP: "any",
		DestIP:   "any",
	})

	return cisco.ACLConfig{
		Name:    aclName,
		Entries: entries,
	}
}

// vlanNetworkAndWildcard extracts the network address and wildcard mask from a VLAN's CIDR.
func vlanNetworkAndWildcard(vlan ciscov1alpha1.CiscoVLAN) (network, wildcard string) {
	_, ipNet, err := net.ParseCIDR(vlan.Spec.CIDR)
	if err != nil {
		return "0.0.0.0", "0.0.0.255"
	}
	networkIP := ipNet.IP.To4()
	if networkIP == nil {
		return "0.0.0.0", "0.0.0.255"
	}
	mask := fmt.Sprintf("%d.%d.%d.%d", ipNet.Mask[0], ipNet.Mask[1], ipNet.Mask[2], ipNet.Mask[3])
	return networkIP.String(), cisco.SubnetToWildcard(mask)
}

// findVLANByName finds a CiscoVLAN in a slice by its metadata name.
func findVLANByName(vlans []ciscov1alpha1.CiscoVLAN, name string) *ciscov1alpha1.CiscoVLAN {
	for i := range vlans {
		if vlans[i].Name == name {
			return &vlans[i]
		}
	}
	return nil
}
