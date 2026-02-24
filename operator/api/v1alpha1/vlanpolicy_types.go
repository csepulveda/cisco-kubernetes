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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PolicyRule defines a single access rule in a VLANPolicy.
type PolicyRule struct {
	// protocol is the network protocol for this rule.
	// +kubebuilder:validation:Enum=tcp;udp;icmp
	Protocol string `json:"protocol"`

	// ports is the list of allowed ports. Ignored if protocol is icmp.
	// +optional
	Ports []int `json:"ports,omitempty"`
}

// VLANPolicySpec defines the desired state of VLANPolicy.
type VLANPolicySpec struct {
	// source is the name of the source CiscoVLAN (metadata.name).
	Source string `json:"source"`

	// destination is the name of the destination CiscoVLAN (metadata.name).
	Destination string `json:"destination"`

	// rules is the list of access rules.
	// +kubebuilder:validation:MinItems=1
	Rules []PolicyRule `json:"rules"`
}

// VLANPolicyStatus defines the observed state of VLANPolicy.
type VLANPolicyStatus struct {
	// state is the current state of the policy on the router.
	// +kubebuilder:validation:Enum=Pending;Applied;Error
	// +optional
	State string `json:"state,omitempty"`

	// message is a human-readable description of the current state.
	// +optional
	Message string `json:"message,omitempty"`

	// aclEntries is the number of ACL entries generated on the router.
	// +optional
	ACLEntries int `json:"aclEntries,omitempty"`

	// observedGeneration is the generation of the spec that was last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// lastReconciled is the last time the policy was reconciled.
	// +optional
	LastReconciled *metav1.Time `json:"lastReconciled,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=vpol
// +kubebuilder:printcolumn:name="Source",type=string,JSONPath=`.spec.source`
// +kubebuilder:printcolumn:name="Destination",type=string,JSONPath=`.spec.destination`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="ACL-Entries",type=integer,JSONPath=`.status.aclEntries`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// VLANPolicy is the Schema for the vlanpolicies API.
// It defines inter-VLAN access rules that are translated to ACLs on the router.
type VLANPolicy struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec VLANPolicySpec `json:"spec"`

	// +optional
	Status VLANPolicyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// VLANPolicyList contains a list of VLANPolicy.
type VLANPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VLANPolicy `json:"items"`
}

func init() {
	SchemeBuilder.Register(&VLANPolicy{}, &VLANPolicyList{})
}
