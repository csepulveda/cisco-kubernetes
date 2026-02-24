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
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
	"github.com/cesarsepulveda/cisco-restconf-operator/internal/cisco"
	"github.com/cesarsepulveda/cisco-restconf-operator/internal/network"
)

const vlanFinalizer = "cisco.io/vlan-finalizer"

// CiscoVLANReconciler reconciles a CiscoVLAN object.
type CiscoVLANReconciler struct {
	client.Client
	Scheme     *runtime.Scheme
	NADManager *network.NADManager
}

// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans/finalizers,verbs=update
// +kubebuilder:rbac:groups=cisco.io,resources=ciscorouterconfigs,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="k8s.cni.cncf.io",resources=network-attachment-definitions,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=cisco.io,resources=vlanpolicies,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch
// +kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;create;update;patch

// Reconcile handles CiscoVLAN create/update/delete events.
func (r *CiscoVLANReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// 1. Fetch the CiscoVLAN CR
	var vlan ciscov1alpha1.CiscoVLAN
	if err := r.Get(ctx, req.NamespacedName, &vlan); err != nil {
		if errors.IsNotFound(err) {
			log.Info("CiscoVLAN resource not found, ignoring (deleted)")
			return ctrl.Result{}, nil
		}
		log.Error(err, "unable to fetch CiscoVLAN")
		return ctrl.Result{}, err
	}

	// 2. Fetch the singleton CiscoRouterConfig
	var routerConfigList ciscov1alpha1.CiscoRouterConfigList
	if err := r.List(ctx, &routerConfigList); err != nil {
		log.Error(err, "unable to list CiscoRouterConfig resources")
		return ctrl.Result{}, err
	}
	if len(routerConfigList.Items) == 0 {
		log.Error(nil, "no CiscoRouterConfig found, cannot reconcile VLAN")
		r.setStatus(ctx, &vlan, "Error", "No CiscoRouterConfig resource found")
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	routerConfig := routerConfigList.Items[0]

	// 3. Read credentials from the referenced Secret
	secretRef := routerConfig.Spec.Router.CredentialsSecret
	var secret corev1.Secret
	if err := r.Get(ctx, types.NamespacedName{Name: secretRef.Name, Namespace: secretRef.Namespace}, &secret); err != nil {
		log.Error(err, "unable to fetch credentials Secret")
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to read credentials secret: %v", err))
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	username := string(secret.Data["username"])
	password := string(secret.Data["password"])

	// 4. Create RESTCONF client
	port := routerConfig.Spec.Router.Port
	if port <= 0 {
		port = 443
	}
	restconfClient := cisco.NewRESTCONFClient(routerConfig.Spec.Router.Host, port, username, password)
	trunkInterface := routerConfig.Spec.Router.TrunkInterface

	// Determine retry backoff from routerConfig
	retryBackoff := time.Duration(routerConfig.Spec.Reconciliation.RetryBackoffSeconds) * time.Second
	if retryBackoff <= 0 {
		retryBackoff = 30 * time.Second
	}

	// Extract short interface number from trunkInterface (e.g. "GigabitEthernet0/0/0" -> "0/0/0")
	shortTrunk := strings.TrimPrefix(trunkInterface, "GigabitEthernet")

	// Get operator namespace and node trunk interface
	operatorNS := routerConfig.Spec.Router.CredentialsSecret.Namespace
	nodeTrunk := routerConfig.Spec.Router.NodeTrunkInterface
	if nodeTrunk == "" {
		nodeTrunk = "enp2s0"
	}

	// 5. Handle deletion
	if !vlan.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&vlan, vlanFinalizer) {
			log.Info("deleting VLAN resources from router", "vlanId", vlan.Spec.VLANId)
			r.setStatus(ctx, &vlan, "Deleting", "Removing VLAN configuration from router")

			// Delete NAD
			if r.NADManager != nil {
				if err := r.NADManager.Delete(ctx, vlan.Name+"-net", operatorNS); err != nil {
					log.Info("failed to delete NAD (may not exist)", "error", err)
				}
			}

			// Delete ACL and remove from interface
			aclName := fmt.Sprintf("VLAN%d_ACL", vlan.Spec.VLANId)
			subifShortName := fmt.Sprintf("%s.%d", shortTrunk, vlan.Spec.VLANId)
			if err := restconfClient.RemoveACLFromInterface(subifShortName); err != nil {
				log.Info("failed to remove ACL from interface (may not exist)", "error", err)
			}
			if err := restconfClient.DeleteACL(aclName); err != nil {
				log.Info("failed to delete ACL (may not exist)", "error", err)
			}
			log.Info("deleted ACL", "aclName", aclName)

			// Update other VLANs' ACLs to remove deny rules toward this VLAN
			activeVLANs, allPolicies, err := r.listActiveVLANsAndPolicies(ctx)
			if err != nil {
				log.Error(err, "failed to list VLANs/policies for ACL update")
			} else {
				// Filter out the VLAN being deleted
				var otherVLANs []ciscov1alpha1.CiscoVLAN
				for i := range activeVLANs {
					if activeVLANs[i].Name != vlan.Name {
						otherVLANs = append(otherVLANs, activeVLANs[i])
					}
				}
				for i := range otherVLANs {
					otherACL := BuildACLForVLAN(otherVLANs[i], otherVLANs, allPolicies)
					if err := restconfClient.CreateACL(otherACL); err != nil {
						log.Error(err, "failed to update ACL for other VLAN", "vlan", otherVLANs[i].Name)
					}
				}
			}

			poolName := fmt.Sprintf("VLAN%d_POOL", vlan.Spec.VLANId)
			if err := restconfClient.DeleteDHCPPool(poolName); err != nil {
				log.Info("DHCP pool delete failed (may already be gone)", "poolName", poolName, "error", err)
			} else {
				log.Info("deleted DHCP pool", "poolName", poolName)
			}

			subifFullName := fmt.Sprintf("%s.%d", trunkInterface, vlan.Spec.VLANId)
			if err := restconfClient.DeleteSubinterface(subifFullName); err != nil {
				log.Info("subinterface delete failed (may already be gone)", "name", subifFullName, "error", err)
			} else {
				log.Info("deleted subinterface", "name", subifFullName)
			}

			// Update ConfigMap (remove this VLAN — pass 0 to not force-include any VLAN)
			if err := r.updateVLANConfigMap(ctx, operatorNS, nodeTrunk, 0); err != nil {
				log.Error(err, "failed to update VLAN ConfigMap")
			}

			controllerutil.RemoveFinalizer(&vlan, vlanFinalizer)
			if err := r.Update(ctx, &vlan); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	// 6. Add finalizer if missing
	if !controllerutil.ContainsFinalizer(&vlan, vlanFinalizer) {
		controllerutil.AddFinalizer(&vlan, vlanFinalizer)
		if err := r.Update(ctx, &vlan); err != nil {
			return ctrl.Result{}, err
		}
		// Re-fetch after Update to get fresh ResourceVersion
		if err := r.Get(ctx, req.NamespacedName, &vlan); err != nil {
			return ctrl.Result{}, err
		}
	}

	// 7. Skip if already Active and spec hasn't changed (compare Generation)
	expectedSubif := fmt.Sprintf("%s.%d", trunkInterface, vlan.Spec.VLANId)
	if vlan.Status.State == "Active" && vlan.Status.RouterSubinterface == expectedSubif &&
		vlan.Status.ObservedGeneration == vlan.Generation {
		return ctrl.Result{}, nil
	}

	// 8. Create/update VLAN on the router
	log.Info("configuring VLAN on router", "vlanId", vlan.Spec.VLANId, "cidr", vlan.Spec.CIDR)
	r.setStatus(ctx, &vlan, "Configuring", "Configuring VLAN on router")

	_, gateway, mask, err := parseCIDR(vlan.Spec.CIDR, vlan.Spec.Gateway)
	if err != nil {
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Invalid CIDR: %v", err))
		return ctrl.Result{}, nil
	}

	subifShortName := fmt.Sprintf("%s.%d", shortTrunk, vlan.Spec.VLANId)
	subifFullName := fmt.Sprintf("%s.%d", trunkInterface, vlan.Spec.VLANId)

	// Create subinterface
	subifConfig := cisco.SubinterfaceConfig{
		Name:       subifShortName,
		VLANId:     vlan.Spec.VLANId,
		IPAddress:  gateway,
		SubnetMask: mask,
	}
	if err := restconfClient.CreateSubinterface(subifConfig); err != nil {
		log.Error(err, "failed to create subinterface")
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to create subinterface: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("created subinterface", "name", subifFullName)

	// Create DHCP pool
	dhcpLeaseHours := routerConfig.Spec.VLANDefaults.DHCPLeaseHours
	if dhcpLeaseHours <= 0 {
		dhcpLeaseHours = 12
	}
	networkAddr, _, _, _ := parseCIDR(vlan.Spec.CIDR, vlan.Spec.Gateway)
	poolName := fmt.Sprintf("VLAN%d_POOL", vlan.Spec.VLANId)
	dhcpConfig := cisco.DHCPPoolConfig{
		PoolName:      poolName,
		Network:       networkAddr,
		Mask:          mask,
		DefaultRouter: gateway,
		DNSServer:     gateway,
		LeaseHours:    dhcpLeaseHours,
	}
	if err := restconfClient.CreateDHCPPool(dhcpConfig); err != nil {
		log.Error(err, "failed to create DHCP pool")
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to create DHCP pool: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("created DHCP pool", "poolName", poolName)

	// Create ACL for this VLAN and apply to subinterface
	activeVLANs, allPolicies, err := r.listActiveVLANsAndPolicies(ctx)
	if err != nil {
		log.Error(err, "failed to list VLANs/policies for ACL creation")
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to list VLANs/policies: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	// Include this VLAN in the list (it may not be Active yet)
	allVLANsIncludingThis := appendIfMissing(activeVLANs, vlan)
	acl := BuildACLForVLAN(vlan, allVLANsIncludingThis, allPolicies)
	if err := restconfClient.CreateACL(acl); err != nil {
		log.Error(err, "failed to create ACL", "aclName", acl.Name)
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to create ACL: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("created ACL", "aclName", acl.Name, "entries", len(acl.Entries))

	if err := restconfClient.ApplyACLToInterface(subifShortName, acl.Name); err != nil {
		log.Error(err, "failed to apply ACL to interface")
		r.setStatus(ctx, &vlan, "Error", fmt.Sprintf("Failed to apply ACL: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("applied ACL to interface", "interface", subifShortName, "acl", acl.Name)

	// Update ACLs of other VLANs (add deny rule toward this new VLAN)
	for i := range activeVLANs {
		if activeVLANs[i].Name == vlan.Name {
			continue
		}
		otherACL := BuildACLForVLAN(activeVLANs[i], allVLANsIncludingThis, allPolicies)
		if err := restconfClient.CreateACL(otherACL); err != nil {
			log.Error(err, "failed to update ACL for other VLAN", "vlan", activeVLANs[i].Name)
		}
	}

	// Exclude gateway IP from DHCP pool (prevents router from assigning .1 to pods)
	if err := restconfClient.CreateDHCPExcludedAddress(gateway, gateway); err != nil {
		log.Error(err, "failed to create DHCP excluded-address")
		// Non-fatal: continue even if excluded-address fails
	} else {
		log.Info("created DHCP excluded-address", "ip", gateway)
	}

	// Create NAD in operator namespace
	if r.NADManager != nil {
		if err := r.NADManager.CreateOrUpdate(ctx, vlan.Name, vlan.Spec.VLANId,
			gateway, nodeTrunk, operatorNS); err != nil {
			log.Error(err, "failed to create NAD")
			// Non-fatal: log and continue (VLAN on router is already configured)
		} else {
			log.Info("created/updated NAD", "name", vlan.Name+"-net", "namespace", operatorNS)
		}
	}

	// Update ConfigMap with active VLAN IDs (include this VLAN which is about to become Active)
	if err := r.updateVLANConfigMap(ctx, operatorNS, nodeTrunk, vlan.Spec.VLANId); err != nil {
		log.Error(err, "failed to update VLAN ConfigMap")
	}

	// Re-fetch before final status update to avoid conflict
	if err := r.Get(ctx, req.NamespacedName, &vlan); err != nil {
		return ctrl.Result{}, err
	}

	// 9. Update status to Active
	now := metav1.Now()
	vlan.Status.State = "Active"
	vlan.Status.RouterSubinterface = subifFullName
	vlan.Status.Message = fmt.Sprintf("VLAN %d configured on %s", vlan.Spec.VLANId, subifFullName)
	vlan.Status.ObservedGeneration = vlan.Generation
	vlan.Status.LastReconciled = &now
	if err := r.Status().Update(ctx, &vlan); err != nil {
		log.Error(err, "unable to update CiscoVLAN status")
		return ctrl.Result{}, err
	}

	log.Info("CiscoVLAN reconciled successfully",
		"vlanId", vlan.Spec.VLANId,
		"subinterface", subifFullName,
		"state", "Active",
	)

	return ctrl.Result{}, nil
}

// updateVLANConfigMap creates or updates the "cisco-vlan-interfaces" ConfigMap
// with the list of active VLAN IDs and trunk interface name.
func (r *CiscoVLANReconciler) updateVLANConfigMap(ctx context.Context, namespace, nodeTrunk string, includeVLANId int) error {
	log := logf.FromContext(ctx)

	// List all active CiscoVLANs
	var vlanList ciscov1alpha1.CiscoVLANList
	if err := r.List(ctx, &vlanList); err != nil {
		return fmt.Errorf("failed to list CiscoVLANs: %w", err)
	}

	vlanIDSet := make(map[int]bool)
	for i := range vlanList.Items {
		v := &vlanList.Items[i]
		if v.Status.State == "Active" && v.DeletionTimestamp.IsZero() {
			vlanIDSet[v.Spec.VLANId] = true
		}
	}
	// Include the VLAN currently being configured (not yet Active in status)
	if includeVLANId > 0 {
		vlanIDSet[includeVLANId] = true
	}

	var vlanIDs []string
	for id := range vlanIDSet {
		vlanIDs = append(vlanIDs, fmt.Sprintf("%d", id))
	}
	sort.Strings(vlanIDs)
	vlansStr := strings.Join(vlanIDs, ",")

	cmName := "cisco-vlan-interfaces"
	var cm corev1.ConfigMap
	err := r.Get(ctx, types.NamespacedName{Name: cmName, Namespace: namespace}, &cm)

	if errors.IsNotFound(err) {
		cm = corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      cmName,
				Namespace: namespace,
			},
			Data: map[string]string{
				"vlans": vlansStr,
				"trunk": nodeTrunk,
			},
		}
		if createErr := r.Create(ctx, &cm); createErr != nil {
			return fmt.Errorf("failed to create ConfigMap: %w", createErr)
		}
		log.Info("created VLAN ConfigMap", "vlans", vlansStr)
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to get ConfigMap: %w", err)
	}

	// Update existing
	if cm.Data == nil {
		cm.Data = make(map[string]string)
	}
	cm.Data["vlans"] = vlansStr
	cm.Data["trunk"] = nodeTrunk
	if updateErr := r.Update(ctx, &cm); updateErr != nil {
		return fmt.Errorf("failed to update ConfigMap: %w", updateErr)
	}
	log.Info("updated VLAN ConfigMap", "vlans", vlansStr)
	return nil
}

// setStatus is a helper that updates the VLAN status state and message.
func (r *CiscoVLANReconciler) setStatus(ctx context.Context, vlan *ciscov1alpha1.CiscoVLAN, state, message string) {
	log := logf.FromContext(ctx)
	vlan.Status.State = state
	vlan.Status.Message = message
	if err := r.Status().Update(ctx, vlan); err != nil {
		log.Error(err, "unable to update CiscoVLAN status", "state", state)
	}
}

// parseCIDR parses a CIDR string and optional gateway into network, gateway, and subnet mask.
// If gateway is empty, the first usable IP of the subnet is used.
func parseCIDR(cidr, gateway string) (network, gw, mask string, err error) {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", "", "", fmt.Errorf("invalid CIDR %q: %w", cidr, err)
	}

	// Force 4-byte IPv4 representation
	networkIP := ipNet.IP.To4()
	if networkIP == nil {
		return "", "", "", fmt.Errorf("CIDR %q is not IPv4", cidr)
	}

	network = networkIP.String()
	mask = fmt.Sprintf("%d.%d.%d.%d", ipNet.Mask[0], ipNet.Mask[1], ipNet.Mask[2], ipNet.Mask[3])

	if gateway != "" {
		gw = gateway
	} else {
		// Use first usable IP (network + 1)
		gwIP := make(net.IP, 4)
		copy(gwIP, networkIP)
		gwIP[3]++
		gw = gwIP.String()
	}

	return network, gw, mask, nil
}

// listActiveVLANsAndPolicies fetches all Active CiscoVLANs and all VLANPolicies.
func (r *CiscoVLANReconciler) listActiveVLANsAndPolicies(ctx context.Context) ([]ciscov1alpha1.CiscoVLAN, []ciscov1alpha1.VLANPolicy, error) {
	var vlanList ciscov1alpha1.CiscoVLANList
	if err := r.List(ctx, &vlanList); err != nil {
		return nil, nil, fmt.Errorf("failed to list CiscoVLANs: %w", err)
	}

	var activeVLANs []ciscov1alpha1.CiscoVLAN
	for i := range vlanList.Items {
		v := &vlanList.Items[i]
		if v.Status.State == "Active" && v.DeletionTimestamp.IsZero() {
			activeVLANs = append(activeVLANs, *v)
		}
	}

	var policyList ciscov1alpha1.VLANPolicyList
	if err := r.List(ctx, &policyList); err != nil {
		return nil, nil, fmt.Errorf("failed to list VLANPolicies: %w", err)
	}

	return activeVLANs, policyList.Items, nil
}

// appendIfMissing appends a VLAN to the slice if it's not already present (by name).
func appendIfMissing(vlans []ciscov1alpha1.CiscoVLAN, vlan ciscov1alpha1.CiscoVLAN) []ciscov1alpha1.CiscoVLAN {
	for i := range vlans {
		if vlans[i].Name == vlan.Name {
			return vlans
		}
	}
	return append(vlans, vlan)
}

// SetupWithManager sets up the controller with the Manager.
func (r *CiscoVLANReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&ciscov1alpha1.CiscoVLAN{}).
		Named("ciscovlan").
		Complete(r)
}
