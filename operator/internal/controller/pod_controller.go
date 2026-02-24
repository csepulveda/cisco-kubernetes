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
	"encoding/json"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
)

const (
	// VLANAnnotation is the annotation key used to assign a pod to a VLAN.
	VLANAnnotation = "cisco.io/vlan"

	// VLANServiceAnnotation triggers creation of a headless Service for the pod's VLAN IP.
	VLANServiceAnnotation = "cisco.io/vlan-service"

	// NetworkStatusAnnotation is set by Multus with network attachment status (including IPs).
	NetworkStatusAnnotation = "k8s.v1.cni.cncf.io/network-status"
)

// NetworkStatus represents a single entry in the Multus network-status annotation.
type NetworkStatus struct {
	Name      string   `json:"name"`
	Interface string   `json:"interface"`
	IPs       []string `json:"ips"`
	Default   bool     `json:"default,omitempty"`
}

// PodReconciler watches Pods with the cisco.io/vlan annotation
// to maintain VLAN activePods count and manage VLAN Services.
type PodReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=endpoints,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans,verbs=get;list;watch
// +kubebuilder:rbac:groups=cisco.io,resources=ciscovlans/status,verbs=get;update;patch

// Reconcile handles Pod create/update/delete events for pods with cisco.io/vlan annotation.
func (r *PodReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var pod corev1.Pod
	if err := r.Get(ctx, req.NamespacedName, &pod); err != nil {
		if client.IgnoreNotFound(err) == nil {
			log.Info("Pod deleted, recalculating activePods", "pod", req.NamespacedName)
			r.cleanupVLANService(ctx, req.Name, req.Namespace)
			return r.handlePodDeletion(ctx)
		}
		log.Error(err, "unable to fetch Pod")
		return ctrl.Result{}, err
	}

	vlanName := pod.Annotations[VLANAnnotation]
	log.Info("reconciling Pod with VLAN annotation",
		"pod", pod.Name,
		"namespace", pod.Namespace,
		"vlan", vlanName,
		"phase", pod.Status.Phase,
	)

	// Fetch CiscoVLAN
	var vlan ciscov1alpha1.CiscoVLAN
	if err := r.Get(ctx, client.ObjectKey{Name: vlanName}, &vlan); err != nil {
		log.Error(err, "CiscoVLAN not found", "vlan", vlanName)
		return ctrl.Result{}, nil
	}

	if _, err := r.updateActivePods(ctx, &vlan); err != nil {
		return ctrl.Result{}, err
	}

	// Handle VLAN Service creation for pods with cisco.io/vlan-service annotation
	if pod.Annotations[VLANServiceAnnotation] == "true" && pod.Status.Phase == corev1.PodRunning {
		networkStatus := pod.Annotations[NetworkStatusAnnotation]
		if networkStatus == "" {
			log.Info("waiting for Multus network-status annotation", "pod", pod.Name)
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
		vlanIP, err := parseVLANIP(networkStatus)
		if err != nil {
			log.Error(err, "failed to parse VLAN IP from network-status", "pod", pod.Name)
			return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
		}
		if err := r.ensureVLANService(ctx, &pod, vlanIP); err != nil {
			log.Error(err, "failed to ensure VLAN Service", "pod", pod.Name)
			return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
		}
	}

	return ctrl.Result{}, nil
}

// parseVLANIP extracts the VLAN IP from the Multus network-status annotation.
// Returns the IP of the non-default interface (net1, not eth0).
func parseVLANIP(networkStatusJSON string) (string, error) {
	var statuses []NetworkStatus
	if err := json.Unmarshal([]byte(networkStatusJSON), &statuses); err != nil {
		return "", fmt.Errorf("failed to parse network-status JSON: %w", err)
	}

	for _, ns := range statuses {
		if ns.Default {
			continue
		}
		if len(ns.IPs) > 0 {
			return ns.IPs[0], nil
		}
	}

	return "", fmt.Errorf("no VLAN IP found in network-status")
}

// ensureVLANService creates or updates a headless Service and Endpoints for a pod's VLAN IP.
func (r *PodReconciler) ensureVLANService(ctx context.Context, pod *corev1.Pod, vlanIP string) error {
	log := logf.FromContext(ctx)
	svcName := pod.Name + "-vlan"

	labels := map[string]string{
		"cisco.io/managed-by": "vlan-operator",
		"cisco.io/pod":        pod.Name,
	}

	// Collect container ports
	var ports []corev1.ServicePort
	var endpointPorts []corev1.EndpointPort
	for _, c := range pod.Spec.Containers {
		for _, p := range c.Ports {
			ports = append(ports, corev1.ServicePort{
				Name:     fmt.Sprintf("port-%d", p.ContainerPort),
				Port:     p.ContainerPort,
				Protocol: p.Protocol,
			})
			endpointPorts = append(endpointPorts, corev1.EndpointPort{
				Name:     fmt.Sprintf("port-%d", p.ContainerPort),
				Port:     p.ContainerPort,
				Protocol: p.Protocol,
			})
		}
	}
	if len(ports) == 0 {
		return nil
	}

	// Default protocol if not set
	for i := range ports {
		if ports[i].Protocol == "" {
			ports[i].Protocol = corev1.ProtocolTCP
		}
	}
	for i := range endpointPorts {
		if endpointPorts[i].Protocol == "" {
			endpointPorts[i].Protocol = corev1.ProtocolTCP
		}
	}

	// Create or update headless Service
	var svc corev1.Service
	err := r.Get(ctx, types.NamespacedName{Name: svcName, Namespace: pod.Namespace}, &svc)
	if errors.IsNotFound(err) {
		svc = corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      svcName,
				Namespace: pod.Namespace,
				Labels:    labels,
			},
			Spec: corev1.ServiceSpec{
				ClusterIP: "None",
				Ports:     ports,
			},
		}
		if err := r.Create(ctx, &svc); err != nil {
			return fmt.Errorf("failed to create Service %s: %w", svcName, err)
		}
		log.Info("created VLAN headless Service", "service", svcName, "vlanIP", vlanIP)
	} else if err != nil {
		return fmt.Errorf("failed to get Service %s: %w", svcName, err)
	}

	// Create or update Endpoints
	var ep corev1.Endpoints
	err = r.Get(ctx, types.NamespacedName{Name: svcName, Namespace: pod.Namespace}, &ep)
	if errors.IsNotFound(err) {
		ep = corev1.Endpoints{
			ObjectMeta: metav1.ObjectMeta{
				Name:      svcName,
				Namespace: pod.Namespace,
				Labels:    labels,
			},
			Subsets: []corev1.EndpointSubset{
				{
					Addresses: []corev1.EndpointAddress{{IP: vlanIP}},
					Ports:     endpointPorts,
				},
			},
		}
		if err := r.Create(ctx, &ep); err != nil {
			return fmt.Errorf("failed to create Endpoints %s: %w", svcName, err)
		}
		log.Info("created VLAN Endpoints", "endpoints", svcName, "vlanIP", vlanIP)
	} else if err != nil {
		return fmt.Errorf("failed to get Endpoints %s: %w", svcName, err)
	} else {
		// Update existing endpoints with current VLAN IP
		ep.Subsets = []corev1.EndpointSubset{
			{
				Addresses: []corev1.EndpointAddress{{IP: vlanIP}},
				Ports:     endpointPorts,
			},
		}
		if err := r.Update(ctx, &ep); err != nil {
			return fmt.Errorf("failed to update Endpoints %s: %w", svcName, err)
		}
		log.Info("updated VLAN Endpoints", "endpoints", svcName, "vlanIP", vlanIP)
	}

	return nil
}

// cleanupVLANService deletes the headless Service and Endpoints for a deleted pod.
func (r *PodReconciler) cleanupVLANService(ctx context.Context, podName, namespace string) {
	log := logf.FromContext(ctx)
	svcName := podName + "-vlan"

	// Delete Service
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: svcName, Namespace: namespace},
	}
	if err := r.Delete(ctx, svc); err != nil && !errors.IsNotFound(err) {
		log.Error(err, "failed to delete VLAN Service", "service", svcName)
	}

	// Delete Endpoints
	ep := &corev1.Endpoints{
		ObjectMeta: metav1.ObjectMeta{Name: svcName, Namespace: namespace},
	}
	if err := r.Delete(ctx, ep); err != nil && !errors.IsNotFound(err) {
		log.Error(err, "failed to delete VLAN Endpoints", "endpoints", svcName)
	}

	log.Info("cleaned up VLAN Service/Endpoints", "service", svcName)
}

// updateActivePods counts running pods with the given VLAN annotation and updates the status.
func (r *PodReconciler) updateActivePods(ctx context.Context, vlan *ciscov1alpha1.CiscoVLAN) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var podList corev1.PodList
	if err := r.List(ctx, &podList); err != nil {
		log.Error(err, "failed to list pods")
		return ctrl.Result{}, err
	}

	count := 0
	for i := range podList.Items {
		p := &podList.Items[i]
		if p.Annotations[VLANAnnotation] == vlan.Name && p.Status.Phase == corev1.PodRunning {
			count++
		}
	}

	if vlan.Status.ActivePods != count {
		vlan.Status.ActivePods = count
		if err := r.Status().Update(ctx, vlan); err != nil {
			log.Error(err, "failed to update activePods", "vlan", vlan.Name, "count", count)
			return ctrl.Result{}, err
		}
		log.Info("updated activePods", "vlan", vlan.Name, "count", count)
	}

	return ctrl.Result{}, nil
}

// handlePodDeletion recalculates activePods for all VLANs when a pod is deleted.
func (r *PodReconciler) handlePodDeletion(ctx context.Context) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var vlanList ciscov1alpha1.CiscoVLANList
	if err := r.List(ctx, &vlanList); err != nil {
		log.Error(err, "failed to list CiscoVLANs")
		return ctrl.Result{}, err
	}

	for i := range vlanList.Items {
		vlan := &vlanList.Items[i]
		if _, err := r.updateActivePods(ctx, vlan); err != nil {
			log.Error(err, "failed to update activePods for VLAN", "vlan", vlan.Name)
		}
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
// Only watches pods that have the cisco.io/vlan annotation.
func (r *PodReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Pod{}).
		WithEventFilter(predicate.Funcs{
			CreateFunc: func(e event.CreateEvent) bool {
				_, ok := e.Object.GetAnnotations()[VLANAnnotation]
				return ok
			},
			UpdateFunc: func(e event.UpdateEvent) bool {
				_, ok := e.ObjectNew.GetAnnotations()[VLANAnnotation]
				return ok
			},
			DeleteFunc: func(e event.DeleteEvent) bool {
				_, ok := e.Object.GetAnnotations()[VLANAnnotation]
				return ok
			},
		}).
		Named("pod-vlan").
		Complete(r)
}
