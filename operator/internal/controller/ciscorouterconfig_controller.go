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
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
	"github.com/cesarsepulveda/cisco-restconf-operator/internal/cisco"
)

// CiscoRouterConfigReconciler reconciles a CiscoRouterConfig object.
type CiscoRouterConfigReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=cisco.io,resources=ciscorouterconfigs,verbs=get;list;watch
// +kubebuilder:rbac:groups=cisco.io,resources=ciscorouterconfigs/status,verbs=get;update;patch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch

// Reconcile validates connectivity to the Cisco router and updates the CiscoRouterConfig status.
func (r *CiscoRouterConfigReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var config ciscov1alpha1.CiscoRouterConfig
	if err := r.Get(ctx, req.NamespacedName, &config); err != nil {
		if errors.IsNotFound(err) {
			log.Info("CiscoRouterConfig resource not found, ignoring (deleted)")
			return ctrl.Result{}, nil
		}
		log.Error(err, "unable to fetch CiscoRouterConfig")
		return ctrl.Result{}, err
	}

	// Determine requeue interval from spec (default 5 minutes)
	intervalMinutes := config.Spec.Reconciliation.IntervalMinutes
	if intervalMinutes <= 0 {
		intervalMinutes = 5
	}
	requeueAfter := time.Duration(intervalMinutes) * time.Minute

	// Read credentials from the referenced Secret
	secretRef := config.Spec.Router.CredentialsSecret
	var secret corev1.Secret
	secretKey := types.NamespacedName{Name: secretRef.Name, Namespace: secretRef.Namespace}
	if err := r.Get(ctx, secretKey, &secret); err != nil {
		log.Error(err, "unable to fetch credentials Secret", "secret", secretKey)
		config.Status.Connected = false
		config.Status.Hostname = ""
		config.Status.Version = ""
		config.Status.Message = fmt.Sprintf("Failed to read credentials secret: %v", err)
		if updateErr := r.Status().Update(ctx, &config); updateErr != nil {
			log.Error(updateErr, "unable to update CiscoRouterConfig status")
		}
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}

	username := string(secret.Data["username"])
	password := string(secret.Data["password"])

	// Create RESTCONF client
	port := config.Spec.Router.Port
	if port <= 0 {
		port = 443
	}
	restconfClient := cisco.NewRESTCONFClient(config.Spec.Router.Host, port, username, password)

	// Query router info
	info, err := restconfClient.GetRouterInfo()
	if err != nil {
		log.Error(err, "failed to connect to router via RESTCONF")
		config.Status.Connected = false
		config.Status.Hostname = ""
		config.Status.Version = ""
		config.Status.Message = fmt.Sprintf("Connection failed: %v", err)
		if updateErr := r.Status().Update(ctx, &config); updateErr != nil {
			log.Error(updateErr, "unable to update CiscoRouterConfig status")
		}
		return ctrl.Result{RequeueAfter: requeueAfter}, nil
	}

	// Success - update status
	now := metav1.Now()
	config.Status.Connected = true
	config.Status.Hostname = info.Hostname
	config.Status.Version = info.Version
	config.Status.Message = fmt.Sprintf("Connected to %s (IOS-XE %s)", info.Hostname, info.Version)
	config.Status.LastConnected = &now

	if err := r.Status().Update(ctx, &config); err != nil {
		log.Error(err, "unable to update CiscoRouterConfig status")
		return ctrl.Result{}, err
	}

	log.Info("router connectivity verified",
		"hostname", info.Hostname,
		"version", info.Version,
	)

	return ctrl.Result{RequeueAfter: requeueAfter}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *CiscoRouterConfigReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&ciscov1alpha1.CiscoRouterConfig{}).
		Named("ciscorouterconfig").
		Complete(r)
}
