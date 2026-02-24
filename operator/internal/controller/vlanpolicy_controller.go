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
)

const policyFinalizer = "cisco.io/policy-finalizer"

// VLANPolicyReconciler reconciles a VLANPolicy object.
type VLANPolicyReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=cisco.io,resources=vlanpolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=cisco.io,resources=vlanpolicies/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=cisco.io,resources=vlanpolicies/finalizers,verbs=update
// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans,verbs=get;list;watch
// +kubebuilder:rbac:groups=cisco.io,resources=ciscorouterconfigs,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

// Reconcile handles VLANPolicy create/update/delete events.
func (r *VLANPolicyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// 1. Fetch the VLANPolicy CR
	var policy ciscov1alpha1.VLANPolicy
	if err := r.Get(ctx, req.NamespacedName, &policy); err != nil {
		if errors.IsNotFound(err) {
			log.Info("VLANPolicy resource not found, ignoring (deleted)")
			return ctrl.Result{}, nil
		}
		log.Error(err, "unable to fetch VLANPolicy")
		return ctrl.Result{}, err
	}

	// 2. Fetch CiscoRouterConfig + create RESTCONF client
	restconfClient, retryBackoff, err := r.buildRESTCONFClient(ctx)
	if err != nil {
		log.Error(err, "failed to build RESTCONF client")
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Failed to connect to router: %v", err))
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	// 3. Handle deletion
	if !policy.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&policy, policyFinalizer) {
			log.Info("deleting VLANPolicy, rebuilding ACLs without this policy",
				"source", policy.Spec.Source, "destination", policy.Spec.Destination)

			// Rebuild ACLs for source and destination VLANs WITHOUT this policy
			if err := r.rebuildACLsExcludingPolicy(ctx, restconfClient, &policy); err != nil {
				log.Error(err, "failed to rebuild ACLs during policy deletion")
				r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Failed to clean up ACLs: %v", err))
				return ctrl.Result{RequeueAfter: retryBackoff}, nil
			}

			controllerutil.RemoveFinalizer(&policy, policyFinalizer)
			if err := r.Update(ctx, &policy); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	// 4. Add finalizer if missing
	if !controllerutil.ContainsFinalizer(&policy, policyFinalizer) {
		controllerutil.AddFinalizer(&policy, policyFinalizer)
		if err := r.Update(ctx, &policy); err != nil {
			return ctrl.Result{}, err
		}
		// Re-fetch after Update
		if err := r.Get(ctx, req.NamespacedName, &policy); err != nil {
			return ctrl.Result{}, err
		}
	}

	// 5. Skip if already Applied and spec hasn't changed
	if policy.Status.State == "Applied" && policy.Status.ObservedGeneration == policy.Generation {
		return ctrl.Result{}, nil
	}

	log.Info("reconciling VLANPolicy",
		"name", policy.Name,
		"source", policy.Spec.Source,
		"destination", policy.Spec.Destination,
		"rules", len(policy.Spec.Rules),
	)

	// 6. Validate source != destination
	if policy.Spec.Source == policy.Spec.Destination {
		r.setStatus(ctx, &policy, "Error", "Source and destination VLANs must be different")
		return ctrl.Result{}, nil
	}

	// 7. Validate source and destination CiscoVLANs exist and are Active
	var sourceVLAN ciscov1alpha1.CiscoVLAN
	if err := r.Get(ctx, types.NamespacedName{Name: policy.Spec.Source}, &sourceVLAN); err != nil {
		if errors.IsNotFound(err) {
			r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Source VLAN %q not found", policy.Spec.Source))
			return ctrl.Result{RequeueAfter: retryBackoff}, nil
		}
		return ctrl.Result{}, err
	}
	if sourceVLAN.Status.State != "Active" {
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Source VLAN %q is not Active (state: %s)", policy.Spec.Source, sourceVLAN.Status.State))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}

	var destVLAN ciscov1alpha1.CiscoVLAN
	if err := r.Get(ctx, types.NamespacedName{Name: policy.Spec.Destination}, &destVLAN); err != nil {
		if errors.IsNotFound(err) {
			r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Destination VLAN %q not found", policy.Spec.Destination))
			return ctrl.Result{RequeueAfter: retryBackoff}, nil
		}
		return ctrl.Result{}, err
	}
	if destVLAN.Status.State != "Active" {
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Destination VLAN %q is not Active (state: %s)", policy.Spec.Destination, destVLAN.Status.State))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}

	// 8. List all active VLANs and policies
	allVLANs, allPolicies, err := r.listActiveVLANsAndPolicies(ctx)
	if err != nil {
		log.Error(err, "failed to list VLANs/policies")
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Failed to list resources: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}

	// 9. Rebuild ACL for source VLAN
	sourceACL := BuildACLForVLAN(sourceVLAN, allVLANs, allPolicies)
	if err := restconfClient.CreateACL(sourceACL); err != nil {
		log.Error(err, "failed to create source ACL", "acl", sourceACL.Name)
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Failed to create source ACL: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("updated source ACL", "acl", sourceACL.Name, "entries", len(sourceACL.Entries))

	// 10. Rebuild ACL for destination VLAN
	destACL := BuildACLForVLAN(destVLAN, allVLANs, allPolicies)
	if err := restconfClient.CreateACL(destACL); err != nil {
		log.Error(err, "failed to create destination ACL", "acl", destACL.Name)
		r.setStatus(ctx, &policy, "Error", fmt.Sprintf("Failed to create destination ACL: %v", err))
		return ctrl.Result{RequeueAfter: retryBackoff}, nil
	}
	log.Info("updated destination ACL", "acl", destACL.Name, "entries", len(destACL.Entries))

	// 11. Re-fetch and update status to Applied
	if err := r.Get(ctx, req.NamespacedName, &policy); err != nil {
		return ctrl.Result{}, err
	}

	now := metav1.Now()
	policy.Status.State = "Applied"
	policy.Status.Message = fmt.Sprintf("ACL rules applied: %s (%d entries), %s (%d entries)",
		sourceACL.Name, len(sourceACL.Entries), destACL.Name, len(destACL.Entries))
	policy.Status.ACLEntries = len(sourceACL.Entries) + len(destACL.Entries)
	policy.Status.ObservedGeneration = policy.Generation
	policy.Status.LastReconciled = &now
	if err := r.Status().Update(ctx, &policy); err != nil {
		log.Error(err, "unable to update VLANPolicy status")
		return ctrl.Result{}, err
	}

	log.Info("VLANPolicy reconciled successfully",
		"name", policy.Name,
		"state", "Applied",
		"sourceACL", sourceACL.Name,
		"destACL", destACL.Name,
	)

	return ctrl.Result{}, nil
}

// buildRESTCONFClient fetches CiscoRouterConfig, reads the Secret, and creates a client.
func (r *VLANPolicyReconciler) buildRESTCONFClient(ctx context.Context) (*cisco.RESTCONFClient, time.Duration, error) {
	var routerConfigList ciscov1alpha1.CiscoRouterConfigList
	if err := r.List(ctx, &routerConfigList); err != nil {
		return nil, 0, fmt.Errorf("unable to list CiscoRouterConfig: %w", err)
	}
	if len(routerConfigList.Items) == 0 {
		return nil, 0, fmt.Errorf("no CiscoRouterConfig resource found")
	}
	routerConfig := routerConfigList.Items[0]

	secretRef := routerConfig.Spec.Router.CredentialsSecret
	var secret corev1.Secret
	if err := r.Get(ctx, types.NamespacedName{Name: secretRef.Name, Namespace: secretRef.Namespace}, &secret); err != nil {
		return nil, 0, fmt.Errorf("unable to fetch credentials secret: %w", err)
	}
	username := string(secret.Data["username"])
	password := string(secret.Data["password"])

	port := routerConfig.Spec.Router.Port
	if port <= 0 {
		port = 443
	}

	retryBackoff := time.Duration(routerConfig.Spec.Reconciliation.RetryBackoffSeconds) * time.Second
	if retryBackoff <= 0 {
		retryBackoff = 30 * time.Second
	}

	client := cisco.NewRESTCONFClient(routerConfig.Spec.Router.Host, port, username, password)
	return client, retryBackoff, nil
}

// listActiveVLANsAndPolicies fetches all Active CiscoVLANs and all VLANPolicies.
func (r *VLANPolicyReconciler) listActiveVLANsAndPolicies(ctx context.Context) ([]ciscov1alpha1.CiscoVLAN, []ciscov1alpha1.VLANPolicy, error) {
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

// rebuildACLsExcludingPolicy rebuilds ACLs for source and destination VLANs,
// excluding the given policy (used during deletion).
func (r *VLANPolicyReconciler) rebuildACLsExcludingPolicy(ctx context.Context, restconfClient *cisco.RESTCONFClient, policy *ciscov1alpha1.VLANPolicy) error {
	allVLANs, allPolicies, err := r.listActiveVLANsAndPolicies(ctx)
	if err != nil {
		return fmt.Errorf("failed to list resources: %w", err)
	}

	// Filter out the policy being deleted
	var filteredPolicies []ciscov1alpha1.VLANPolicy
	for i := range allPolicies {
		if allPolicies[i].Name != policy.Name {
			filteredPolicies = append(filteredPolicies, allPolicies[i])
		}
	}

	// Rebuild source VLAN ACL
	sourceVLAN := findVLANByName(allVLANs, policy.Spec.Source)
	if sourceVLAN != nil {
		sourceACL := BuildACLForVLAN(*sourceVLAN, allVLANs, filteredPolicies)
		if err := restconfClient.CreateACL(sourceACL); err != nil {
			return fmt.Errorf("failed to rebuild source ACL %s: %w", sourceACL.Name, err)
		}
	}

	// Rebuild destination VLAN ACL
	destVLAN := findVLANByName(allVLANs, policy.Spec.Destination)
	if destVLAN != nil {
		destACL := BuildACLForVLAN(*destVLAN, allVLANs, filteredPolicies)
		if err := restconfClient.CreateACL(destACL); err != nil {
			return fmt.Errorf("failed to rebuild destination ACL %s: %w", destACL.Name, err)
		}
	}

	return nil
}

// setStatus is a helper that updates the VLANPolicy status state and message.
func (r *VLANPolicyReconciler) setStatus(ctx context.Context, policy *ciscov1alpha1.VLANPolicy, state, message string) {
	log := logf.FromContext(ctx)
	policy.Status.State = state
	policy.Status.Message = message
	if err := r.Status().Update(ctx, policy); err != nil {
		log.Error(err, "unable to update VLANPolicy status", "state", state)
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *VLANPolicyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&ciscov1alpha1.VLANPolicy{}).
		Named("vlanpolicy").
		Complete(r)
}
