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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
	"github.com/cesarsepulveda/cisco-restconf-operator/internal/cisco"
)

var _ = Describe("ACL Builder", func() {
	// Helper to create a CiscoVLAN for tests
	makeVLAN := func(name string, vlanId int, cidr string) ciscov1alpha1.CiscoVLAN {
		return ciscov1alpha1.CiscoVLAN{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Spec: ciscov1alpha1.CiscoVLANSpec{
				VLANId: vlanId,
				CIDR:   cidr,
				DHCPRange: ciscov1alpha1.DHCPRange{
					Start: "172.16.10.100",
					End:   "172.16.10.200",
				},
			},
		}
	}

	Describe("SubnetToWildcard", func() {
		It("should convert 255.255.255.0 to 0.0.0.255", func() {
			Expect(cisco.SubnetToWildcard("255.255.255.0")).To(Equal("0.0.0.255"))
		})

		It("should convert 255.255.0.0 to 0.0.255.255", func() {
			Expect(cisco.SubnetToWildcard("255.255.0.0")).To(Equal("0.0.255.255"))
		})

		It("should convert 255.255.255.128 to 0.0.0.127", func() {
			Expect(cisco.SubnetToWildcard("255.255.255.128")).To(Equal("0.0.0.127"))
		})

		It("should convert 255.0.0.0 to 0.255.255.255", func() {
			Expect(cisco.SubnetToWildcard("255.0.0.0")).To(Equal("0.255.255.255"))
		})

		It("should return default for invalid mask", func() {
			Expect(cisco.SubnetToWildcard("invalid")).To(Equal("0.0.0.255"))
		})
	})

	Describe("BuildACLForVLAN", func() {
		Context("with a single VLAN and no policies", func() {
			It("should create base ACL with intra-VLAN permit and permit any any", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10}
				policies := []ciscov1alpha1.VLANPolicy{}

				acl := BuildACLForVLAN(vlan10, allVLANs, policies)

				Expect(acl.Name).To(Equal("VLAN10_ACL"))
				Expect(acl.Entries).To(HaveLen(2)) // intra-VLAN + permit any any

				// Entry 0: permit intra-VLAN
				Expect(acl.Entries[0].Action).To(Equal("permit"))
				Expect(acl.Entries[0].Protocol).To(Equal("ip"))
				Expect(acl.Entries[0].SourceIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[0].SourceMask).To(Equal("0.0.0.255"))
				Expect(acl.Entries[0].DestIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[0].DestMask).To(Equal("0.0.0.255"))

				// Entry 1: permit any any
				Expect(acl.Entries[1].Action).To(Equal("permit"))
				Expect(acl.Entries[1].Protocol).To(Equal("ip"))
				Expect(acl.Entries[1].SourceIP).To(Equal("any"))
				Expect(acl.Entries[1].DestIP).To(Equal("any"))
				Expect(acl.Entries[1].Sequence).To(Equal(1000))
			})
		})

		Context("with multiple VLANs and no policies", func() {
			It("should create ACL with intra-VLAN, deny inter-VLAN, and permit any any", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
				vlan30 := makeVLAN("vlan-30", 30, "172.16.30.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20, vlan30}
				policies := []ciscov1alpha1.VLANPolicy{}

				acl := BuildACLForVLAN(vlan10, allVLANs, policies)

				Expect(acl.Name).To(Equal("VLAN10_ACL"))
				// Expected: intra-VLAN + deny vlan20 + deny vlan30 + permit any any = 4
				Expect(acl.Entries).To(HaveLen(4))

				// Entry 0: permit intra-VLAN
				Expect(acl.Entries[0].Action).To(Equal("permit"))
				Expect(acl.Entries[0].Protocol).To(Equal("ip"))
				Expect(acl.Entries[0].SourceIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[0].DestIP).To(Equal("172.16.10.0"))

				// Entry 1: deny toward vlan-20
				Expect(acl.Entries[1].Action).To(Equal("deny"))
				Expect(acl.Entries[1].Protocol).To(Equal("ip"))
				Expect(acl.Entries[1].SourceIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[1].DestIP).To(Equal("172.16.20.0"))
				Expect(acl.Entries[1].DestMask).To(Equal("0.0.0.255"))

				// Entry 2: deny toward vlan-30
				Expect(acl.Entries[2].Action).To(Equal("deny"))
				Expect(acl.Entries[2].Protocol).To(Equal("ip"))
				Expect(acl.Entries[2].DestIP).To(Equal("172.16.30.0"))

				// Entry 3: permit any any
				Expect(acl.Entries[3].Action).To(Equal("permit"))
				Expect(acl.Entries[3].SourceIP).To(Equal("any"))
				Expect(acl.Entries[3].DestIP).To(Equal("any"))
				Expect(acl.Entries[3].Sequence).To(Equal(1000))
			})
		})

		Context("with TCP policy (source VLAN)", func() {
			It("should add permit rules before deny rules", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20}

				policy := ciscov1alpha1.VLANPolicy{
					ObjectMeta: metav1.ObjectMeta{Name: "allow-db"},
					Spec: ciscov1alpha1.VLANPolicySpec{
						Source:      "vlan-10",
						Destination: "vlan-20",
						Rules: []ciscov1alpha1.PolicyRule{
							{Protocol: "tcp", Ports: []int{5432, 6379}},
						},
					},
				}
				policies := []ciscov1alpha1.VLANPolicy{policy}

				acl := BuildACLForVLAN(vlan10, allVLANs, policies)

				Expect(acl.Name).To(Equal("VLAN10_ACL"))
				// Expected: permit tcp 5432 + permit tcp 6379 + intra-VLAN + deny vlan20 + permit any any = 5
				Expect(acl.Entries).To(HaveLen(5))

				// Entry 0: permit tcp to vlan-20 port 5432
				Expect(acl.Entries[0].Action).To(Equal("permit"))
				Expect(acl.Entries[0].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[0].SourceIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[0].SourceMask).To(Equal("0.0.0.255"))
				Expect(acl.Entries[0].DestIP).To(Equal("172.16.20.0"))
				Expect(acl.Entries[0].DestMask).To(Equal("0.0.0.255"))
				Expect(acl.Entries[0].DestPort).To(Equal(5432))
				Expect(acl.Entries[0].Established).To(BeFalse())

				// Entry 1: permit tcp to vlan-20 port 6379
				Expect(acl.Entries[1].Action).To(Equal("permit"))
				Expect(acl.Entries[1].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[1].DestPort).To(Equal(6379))

				// Entry 2: permit intra-VLAN
				Expect(acl.Entries[2].Action).To(Equal("permit"))
				Expect(acl.Entries[2].Protocol).To(Equal("ip"))

				// Entry 3: deny vlan-20
				Expect(acl.Entries[3].Action).To(Equal("deny"))

				// Entry 4: permit any any
				Expect(acl.Entries[4].Sequence).To(Equal(1000))

				// Verify sequencing: permits < deny < permit any any
				for i := 0; i < len(acl.Entries)-2; i++ {
					Expect(acl.Entries[i].Sequence).To(BeNumerically("<", acl.Entries[i+1].Sequence))
				}
			})
		})

		Context("with TCP policy (destination VLAN - established)", func() {
			It("should add established return traffic rules", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20}

				policy := ciscov1alpha1.VLANPolicy{
					ObjectMeta: metav1.ObjectMeta{Name: "allow-db"},
					Spec: ciscov1alpha1.VLANPolicySpec{
						Source:      "vlan-10",
						Destination: "vlan-20",
						Rules: []ciscov1alpha1.PolicyRule{
							{Protocol: "tcp", Ports: []int{5432}},
						},
					},
				}
				policies := []ciscov1alpha1.VLANPolicy{policy}

				// Build ACL for the DESTINATION VLAN (vlan-20)
				acl := BuildACLForVLAN(vlan20, allVLANs, policies)

				Expect(acl.Name).To(Equal("VLAN20_ACL"))
				// Expected: established tcp + intra-VLAN + deny vlan10 + permit any any = 4
				Expect(acl.Entries).To(HaveLen(4))

				// Entry 0: permit established return traffic
				Expect(acl.Entries[0].Action).To(Equal("permit"))
				Expect(acl.Entries[0].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[0].SourceIP).To(Equal("172.16.20.0"))
				Expect(acl.Entries[0].DestIP).To(Equal("172.16.10.0"))
				Expect(acl.Entries[0].Established).To(BeTrue())
				Expect(acl.Entries[0].DestPort).To(Equal(0)) // No port for established

				// Entry 1: permit intra-VLAN
				Expect(acl.Entries[1].Action).To(Equal("permit"))
				Expect(acl.Entries[1].Protocol).To(Equal("ip"))
			})
		})

		Context("with ICMP policy", func() {
			It("should add bidirectional ICMP rules without established", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20}

				policy := ciscov1alpha1.VLANPolicy{
					ObjectMeta: metav1.ObjectMeta{Name: "allow-ping"},
					Spec: ciscov1alpha1.VLANPolicySpec{
						Source:      "vlan-10",
						Destination: "vlan-20",
						Rules: []ciscov1alpha1.PolicyRule{
							{Protocol: "icmp"},
						},
					},
				}
				policies := []ciscov1alpha1.VLANPolicy{policy}

				// Source VLAN ACL
				srcACL := BuildACLForVLAN(vlan10, allVLANs, policies)
				// Expected: permit icmp to vlan20 + intra-VLAN + deny vlan20 + permit any any = 4
				Expect(srcACL.Entries).To(HaveLen(4))
				Expect(srcACL.Entries[0].Action).To(Equal("permit"))
				Expect(srcACL.Entries[0].Protocol).To(Equal("icmp"))
				Expect(srcACL.Entries[0].DestPort).To(Equal(0))
				Expect(srcACL.Entries[0].Established).To(BeFalse())

				// Destination VLAN ACL
				dstACL := BuildACLForVLAN(vlan20, allVLANs, policies)
				// Expected: permit icmp return + intra-VLAN + deny vlan10 + permit any any = 4
				Expect(dstACL.Entries).To(HaveLen(4))
				Expect(dstACL.Entries[0].Action).To(Equal("permit"))
				Expect(dstACL.Entries[0].Protocol).To(Equal("icmp"))
				Expect(dstACL.Entries[0].Established).To(BeFalse()) // ICMP has no established
			})
		})

		Context("with multiple policies", func() {
			It("should combine rules from all applicable policies", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
				vlan30 := makeVLAN("vlan-30", 30, "172.16.30.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20, vlan30}

				policies := []ciscov1alpha1.VLANPolicy{
					{
						ObjectMeta: metav1.ObjectMeta{Name: "vlan10-to-vlan20"},
						Spec: ciscov1alpha1.VLANPolicySpec{
							Source:      "vlan-10",
							Destination: "vlan-20",
							Rules: []ciscov1alpha1.PolicyRule{
								{Protocol: "tcp", Ports: []int{5432}},
							},
						},
					},
					{
						ObjectMeta: metav1.ObjectMeta{Name: "vlan10-to-vlan30"},
						Spec: ciscov1alpha1.VLANPolicySpec{
							Source:      "vlan-10",
							Destination: "vlan-30",
							Rules: []ciscov1alpha1.PolicyRule{
								{Protocol: "tcp", Ports: []int{80, 443}},
							},
						},
					},
				}

				acl := BuildACLForVLAN(vlan10, allVLANs, policies)

				// Expected:
				// permit tcp 10->20:5432
				// permit tcp 10->30:80
				// permit tcp 10->30:443
				// permit intra-VLAN
				// deny 10->20
				// deny 10->30
				// permit any any
				Expect(acl.Entries).To(HaveLen(7))

				// Verify policy rules come first
				Expect(acl.Entries[0].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[0].DestPort).To(Equal(5432))
				Expect(acl.Entries[1].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[1].DestPort).To(Equal(80))
				Expect(acl.Entries[2].Protocol).To(Equal("tcp"))
				Expect(acl.Entries[2].DestPort).To(Equal(443))

				// Verify intra-VLAN
				Expect(acl.Entries[3].Action).To(Equal("permit"))
				Expect(acl.Entries[3].Protocol).To(Equal("ip"))

				// Verify deny inter-VLAN
				Expect(acl.Entries[4].Action).To(Equal("deny"))
				Expect(acl.Entries[5].Action).To(Equal("deny"))

				// Verify permit any any last
				Expect(acl.Entries[6].Sequence).To(Equal(1000))
			})
		})

		Context("with policy referencing non-existent VLAN", func() {
			It("should skip rules for non-existent destination VLAN", func() {
				vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10}

				policy := ciscov1alpha1.VLANPolicy{
					ObjectMeta: metav1.ObjectMeta{Name: "orphan-policy"},
					Spec: ciscov1alpha1.VLANPolicySpec{
						Source:      "vlan-10",
						Destination: "vlan-nonexistent",
						Rules: []ciscov1alpha1.PolicyRule{
							{Protocol: "tcp", Ports: []int{80}},
						},
					},
				}
				policies := []ciscov1alpha1.VLANPolicy{policy}

				acl := BuildACLForVLAN(vlan10, allVLANs, policies)

				// Should only have intra-VLAN + permit any any (policy skipped)
				Expect(acl.Entries).To(HaveLen(2))
			})
		})

		Context("with /16 subnet", func() {
			It("should handle different subnet masks correctly", func() {
				vlan10 := makeVLAN("vlan-10", 10, "10.0.0.0/16")
				allVLANs := []ciscov1alpha1.CiscoVLAN{vlan10}

				acl := BuildACLForVLAN(vlan10, allVLANs, nil)

				Expect(acl.Entries[0].SourceIP).To(Equal("10.0.0.0"))
				Expect(acl.Entries[0].SourceMask).To(Equal("0.0.255.255"))
				Expect(acl.Entries[0].DestIP).To(Equal("10.0.0.0"))
				Expect(acl.Entries[0].DestMask).To(Equal("0.0.255.255"))
			})
		})
	})

	Describe("vlanNetworkAndWildcard", func() {
		It("should extract network and wildcard from VLAN CIDR", func() {
			vlan := makeVLAN("vlan-10", 10, "172.16.10.0/24")
			net, wild := vlanNetworkAndWildcard(vlan)
			Expect(net).To(Equal("172.16.10.0"))
			Expect(wild).To(Equal("0.0.0.255"))
		})

		It("should return defaults for invalid CIDR", func() {
			vlan := ciscov1alpha1.CiscoVLAN{
				Spec: ciscov1alpha1.CiscoVLANSpec{CIDR: "invalid"},
			}
			net, wild := vlanNetworkAndWildcard(vlan)
			Expect(net).To(Equal("0.0.0.0"))
			Expect(wild).To(Equal("0.0.0.255"))
		})
	})

	Describe("findVLANByName", func() {
		It("should find an existing VLAN by name", func() {
			vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
			vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
			vlans := []ciscov1alpha1.CiscoVLAN{vlan10, vlan20}

			found := findVLANByName(vlans, "vlan-20")
			Expect(found).NotTo(BeNil())
			Expect(found.Spec.VLANId).To(Equal(20))
		})

		It("should return nil for non-existent VLAN", func() {
			vlans := []ciscov1alpha1.CiscoVLAN{
				makeVLAN("vlan-10", 10, "172.16.10.0/24"),
			}
			found := findVLANByName(vlans, "vlan-99")
			Expect(found).To(BeNil())
		})
	})

	Describe("appendIfMissing", func() {
		It("should append a VLAN if not in the slice", func() {
			vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
			vlan20 := makeVLAN("vlan-20", 20, "172.16.20.0/24")
			vlans := []ciscov1alpha1.CiscoVLAN{vlan10}

			result := appendIfMissing(vlans, vlan20)
			Expect(result).To(HaveLen(2))
		})

		It("should not duplicate a VLAN already in the slice", func() {
			vlan10 := makeVLAN("vlan-10", 10, "172.16.10.0/24")
			vlans := []ciscov1alpha1.CiscoVLAN{vlan10}

			result := appendIfMissing(vlans, vlan10)
			Expect(result).To(HaveLen(1))
		})
	})
})
