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

package network

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var nadGVK = schema.GroupVersionKind{
	Group:   "k8s.cni.cncf.io",
	Version: "v1",
	Kind:    "NetworkAttachmentDefinition",
}

// NADManager manages NetworkAttachmentDefinition resources for Multus CNI.
// It creates macvlan NADs that allow pods to get a second interface on a VLAN.
type NADManager struct {
	client client.Client
}

// NewNADManager creates a new NADManager.
func NewNADManager(c client.Client) *NADManager {
	return &NADManager{client: c}
}

// CreateOrUpdate creates or updates a NetworkAttachmentDefinition for a VLAN.
// The NAD configures a macvlan + DHCP + sbr plugin chain on the node trunk NIC's VLAN sub-interface.
// DHCP IPAM gets IPs from the router's DHCP server; sbr adds source-based routing so
// traffic from the VLAN IP exits via the VLAN gateway instead of the default route.
func (m *NADManager) CreateOrUpdate(ctx context.Context, vlanName string, vlanId int,
	gateway string, nodeTrunk string, namespace string) error {

	nadConfig := fmt.Sprintf(`{
  "cniVersion": "0.3.1",
  "name": "%s-net",
  "plugins": [
    {
      "type": "macvlan",
      "master": "%s.%d",
      "mode": "bridge",
      "ipam": { "type": "dhcp" }
    },
    { "type": "sbr" },
    { "type": "vlan-route" }
  ]
}`, vlanName, nodeTrunk, vlanId)

	nadName := vlanName + "-net"

	existing := &unstructured.Unstructured{}
	existing.SetGroupVersionKind(nadGVK)
	err := m.client.Get(ctx, types.NamespacedName{Name: nadName, Namespace: namespace}, existing)

	if errors.IsNotFound(err) {
		nad := &unstructured.Unstructured{}
		nad.SetGroupVersionKind(nadGVK)
		nad.SetName(nadName)
		nad.SetNamespace(namespace)
		nad.Object["spec"] = map[string]interface{}{
			"config": nadConfig,
		}
		return m.client.Create(ctx, nad)
	}
	if err != nil {
		return fmt.Errorf("failed to get NAD %s: %w", nadName, err)
	}

	// Update existing
	existing.Object["spec"] = map[string]interface{}{
		"config": nadConfig,
	}
	return m.client.Update(ctx, existing)
}

// Delete removes a NetworkAttachmentDefinition by name.
func (m *NADManager) Delete(ctx context.Context, nadName string, namespace string) error {
	nad := &unstructured.Unstructured{}
	nad.SetGroupVersionKind(nadGVK)
	nad.SetName(nadName)
	nad.SetNamespace(namespace)
	err := m.client.Delete(ctx, nad)
	if errors.IsNotFound(err) {
		return nil
	}
	return err
}

// NewNADObjectMeta is a helper to create ObjectMeta for tests.
func NewNADObjectMeta(name, namespace string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:      name,
		Namespace: namespace,
	}
}
