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

// CredentialsSecretRef references a Kubernetes Secret containing router credentials.
type CredentialsSecretRef struct {
	// name is the name of the Secret.
	Name string `json:"name"`

	// namespace is the namespace of the Secret.
	Namespace string `json:"namespace"`
}

// RouterConfig holds the connection details for the Cisco router.
type RouterConfig struct {
	// host is the IP address or hostname of the router.
	Host string `json:"host"`

	// port is the RESTCONF HTTPS port.
	// +kubebuilder:default=443
	// +optional
	Port int `json:"port,omitempty"`

	// credentialsSecret references the Secret containing username and password.
	CredentialsSecret CredentialsSecretRef `json:"credentialsSecret"`

	// trunkInterface is the router's trunk interface name (e.g., GigabitEthernet0/0/0).
	TrunkInterface string `json:"trunkInterface"`

	// nodeTrunkInterface is the trunk NIC name on cluster nodes (e.g., enp2s0).
	// Used for VLAN sub-interface creation and NAD configuration.
	// +kubebuilder:default="enp2s0"
	// +optional
	NodeTrunkInterface string `json:"nodeTrunkInterface,omitempty"`
}

// ReconciliationConfig holds reconciliation behavior settings.
type ReconciliationConfig struct {
	// intervalMinutes is the periodic reconciliation interval in minutes.
	// +kubebuilder:default=5
	// +optional
	IntervalMinutes int `json:"intervalMinutes,omitempty"`

	// retryBackoffSeconds is the initial backoff duration for retries in seconds.
	// +kubebuilder:default=30
	// +optional
	RetryBackoffSeconds int `json:"retryBackoffSeconds,omitempty"`

	// maxRetries is the maximum number of retries before marking as Error.
	// +kubebuilder:default=3
	// +optional
	MaxRetries int `json:"maxRetries,omitempty"`
}

// VLANDefaultsConfig holds default values for VLAN creation.
type VLANDefaultsConfig struct {
	// cidrPrefix is the default CIDR prefix for auto-generated subnets.
	// +kubebuilder:default="172.16"
	// +optional
	CIDRPrefix string `json:"cidrPrefix,omitempty"`

	// dhcpLeaseHours is the default DHCP lease duration in hours.
	// +kubebuilder:default=12
	// +optional
	DHCPLeaseHours int `json:"dhcpLeaseHours,omitempty"`
}

// CiscoRouterConfigSpec defines the desired state of CiscoRouterConfig.
type CiscoRouterConfigSpec struct {
	// router holds the connection details for the Cisco router.
	Router RouterConfig `json:"router"`

	// reconciliation holds reconciliation behavior settings.
	// +optional
	Reconciliation ReconciliationConfig `json:"reconciliation,omitempty"`

	// vlanDefaults holds default values for VLAN creation.
	// +optional
	VLANDefaults VLANDefaultsConfig `json:"vlanDefaults,omitempty"`
}

// CiscoRouterConfigStatus defines the observed state of CiscoRouterConfig.
type CiscoRouterConfigStatus struct {
	// connected indicates whether the operator can reach the router.
	// +optional
	Connected bool `json:"connected,omitempty"`

	// hostname is the router's configured hostname.
	// +optional
	Hostname string `json:"hostname,omitempty"`

	// version is the IOS-XE version running on the router.
	// +optional
	Version string `json:"version,omitempty"`

	// message is a human-readable description of the connection status.
	// +optional
	Message string `json:"message,omitempty"`

	// lastConnected is the last time the operator successfully connected to the router.
	// +optional
	LastConnected *metav1.Time `json:"lastConnected,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:printcolumn:name="Host",type=string,JSONPath=`.spec.router.host`
// +kubebuilder:printcolumn:name="Connected",type=boolean,JSONPath=`.status.connected`
// +kubebuilder:printcolumn:name="Message",type=string,JSONPath=`.status.message`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// CiscoRouterConfig is the Schema for the ciscorouterconfigs API.
// It is a singleton resource that configures the operator's connection to the Cisco router.
type CiscoRouterConfig struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec CiscoRouterConfigSpec `json:"spec"`

	// +optional
	Status CiscoRouterConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CiscoRouterConfigList contains a list of CiscoRouterConfig.
type CiscoRouterConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CiscoRouterConfig `json:"items"`
}

func init() {
	SchemeBuilder.Register(&CiscoRouterConfig{}, &CiscoRouterConfigList{})
}
