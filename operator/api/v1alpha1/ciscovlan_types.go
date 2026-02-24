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

// DHCPRange defines the DHCP IP range for a VLAN.
type DHCPRange struct {
	// start is the first IP address in the DHCP range.
	// +kubebuilder:validation:Pattern=`^(\d{1,3}\.){3}\d{1,3}$`
	Start string `json:"start"`

	// end is the last IP address in the DHCP range.
	// +kubebuilder:validation:Pattern=`^(\d{1,3}\.){3}\d{1,3}$`
	End string `json:"end"`
}

// CiscoVLANSpec defines the desired state of CiscoVLAN.
type CiscoVLANSpec struct {
	// vlanId is the 802.1Q VLAN ID. Range 2-4094. VLAN 1 is reserved for management.
	// +kubebuilder:validation:Minimum=2
	// +kubebuilder:validation:Maximum=4094
	VLANId int `json:"vlanId"`

	// cidr is the subnet CIDR for this VLAN. Must be within 172.16.0.0/12.
	// +kubebuilder:validation:Pattern=`^(\d{1,3}\.){3}\d{1,3}/\d{1,2}$`
	CIDR string `json:"cidr"`

	// gateway is the gateway IP (router). If omitted, the first IP of the CIDR is used.
	// +kubebuilder:validation:Pattern=`^(\d{1,3}\.){3}\d{1,3}$`
	// +optional
	Gateway string `json:"gateway,omitempty"`

	// dhcpRange defines the DHCP IP pool range for the router.
	DHCPRange DHCPRange `json:"dhcpRange"`
}

// CiscoVLANStatus defines the observed state of CiscoVLAN.
type CiscoVLANStatus struct {
	// state is the current state of the VLAN on the router.
	// +kubebuilder:validation:Enum=Pending;Configuring;Active;Error;Deleting
	// +optional
	State string `json:"state,omitempty"`

	// message is a human-readable description of the current state or error.
	// +optional
	Message string `json:"message,omitempty"`

	// routerSubinterface is the name of the subinterface created on the router.
	// +optional
	RouterSubinterface string `json:"routerSubinterface,omitempty"`

	// activePods is the number of pods currently using this VLAN.
	// +optional
	ActivePods int `json:"activePods,omitempty"`

	// observedGeneration is the generation of the spec that was last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// lastReconciled is the last time the VLAN was reconciled with the router.
	// +optional
	LastReconciled *metav1.Time `json:"lastReconciled,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=cvlan
// +kubebuilder:printcolumn:name="VLAN-ID",type=integer,JSONPath=`.spec.vlanId`
// +kubebuilder:printcolumn:name="CIDR",type=string,JSONPath=`.spec.cidr`
// +kubebuilder:printcolumn:name="Gateway",type=string,JSONPath=`.spec.gateway`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="Pods",type=integer,JSONPath=`.status.activePods`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CiscoVLAN is the Schema for the ciscovlans API.
// It defines a VLAN with its network configuration to be applied on the Cisco router.
type CiscoVLAN struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec CiscoVLANSpec `json:"spec"`

	// +optional
	Status CiscoVLANStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CiscoVLANList contains a list of CiscoVLAN.
type CiscoVLANList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CiscoVLAN `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CiscoVLAN{}, &CiscoVLANList{})
}
