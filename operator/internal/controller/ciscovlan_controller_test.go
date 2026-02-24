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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
)

var _ = Describe("CiscoVLAN Controller", func() {
	const (
		vlanName        = "test-vlan-10"
		secretName      = "cvlan-router-creds"
		secretNamespace = "default"
		routerCfgName   = "cvlan-router-cfg"
	)

	ctx := context.Background()

	Context("When no CiscoRouterConfig exists", func() {
		var vlan *ciscov1alpha1.CiscoVLAN

		BeforeEach(func() {
			vlan = &ciscov1alpha1.CiscoVLAN{
				ObjectMeta: metav1.ObjectMeta{
					Name: "vlan-no-router",
				},
				Spec: ciscov1alpha1.CiscoVLANSpec{
					VLANId: 50,
					CIDR:   "172.16.50.0/24",
					DHCPRange: ciscov1alpha1.DHCPRange{
						Start: "172.16.50.100",
						End:   "172.16.50.200",
					},
				},
			}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: vlan.Name}, &ciscov1alpha1.CiscoVLAN{})
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, vlan)).To(Succeed())
			}
		})

		AfterEach(func() {
			resource := &ciscov1alpha1.CiscoVLAN{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: vlan.Name}, resource)
			if err == nil {
				// Remove finalizer if present so we can delete
				if controllerutil.ContainsFinalizer(resource, vlanFinalizer) {
					controllerutil.RemoveFinalizer(resource, vlanFinalizer)
					Expect(k8sClient.Update(ctx, resource)).To(Succeed())
				}
				Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
			}
		})

		It("should set status to Error when no CiscoRouterConfig exists", func() {
			reconciler := &CiscoVLANReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: vlan.Name},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			var updated ciscov1alpha1.CiscoVLAN
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: vlan.Name}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("No CiscoRouterConfig"))
		})
	})

	Context("When CiscoRouterConfig exists but router is unreachable", func() {
		var vlan *ciscov1alpha1.CiscoVLAN

		BeforeEach(func() {
			// Ensure namespace
			ns := &corev1.Namespace{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: secretNamespace}, ns)
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, &corev1.Namespace{
					ObjectMeta: metav1.ObjectMeta{Name: secretNamespace},
				})).To(Succeed())
			}

			// Create secret
			secret := &corev1.Secret{}
			err = k8sClient.Get(ctx, types.NamespacedName{Name: secretName, Namespace: secretNamespace}, secret)
			if errors.IsNotFound(err) {
				secret = &corev1.Secret{
					ObjectMeta: metav1.ObjectMeta{
						Name:      secretName,
						Namespace: secretNamespace,
					},
					Data: map[string][]byte{
						"username": []byte("admin"),
						"password": []byte("cisco123"),
					},
				}
				Expect(k8sClient.Create(ctx, secret)).To(Succeed())
			}

			// Create CiscoRouterConfig
			cfg := &ciscov1alpha1.CiscoRouterConfig{}
			err = k8sClient.Get(ctx, types.NamespacedName{Name: routerCfgName}, cfg)
			if errors.IsNotFound(err) {
				cfg = &ciscov1alpha1.CiscoRouterConfig{
					ObjectMeta: metav1.ObjectMeta{
						Name: routerCfgName,
					},
					Spec: ciscov1alpha1.CiscoRouterConfigSpec{
						Router: ciscov1alpha1.RouterConfig{
							Host: "127.0.0.1",
							Port: 44399,
							CredentialsSecret: ciscov1alpha1.CredentialsSecretRef{
								Name:      secretName,
								Namespace: secretNamespace,
							},
							TrunkInterface: "GigabitEthernet0/0/0",
						},
						Reconciliation: ciscov1alpha1.ReconciliationConfig{
							RetryBackoffSeconds: 5,
						},
					},
				}
				Expect(k8sClient.Create(ctx, cfg)).To(Succeed())
			}

			// Create VLAN
			vlan = &ciscov1alpha1.CiscoVLAN{
				ObjectMeta: metav1.ObjectMeta{
					Name: vlanName,
				},
				Spec: ciscov1alpha1.CiscoVLANSpec{
					VLANId: 10,
					CIDR:   "172.16.10.0/24",
					DHCPRange: ciscov1alpha1.DHCPRange{
						Start: "172.16.10.100",
						End:   "172.16.10.200",
					},
				},
			}
			err = k8sClient.Get(ctx, types.NamespacedName{Name: vlanName}, &ciscov1alpha1.CiscoVLAN{})
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, vlan)).To(Succeed())
			}
		})

		AfterEach(func() {
			// Clean up VLAN
			resource := &ciscov1alpha1.CiscoVLAN{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: vlanName}, resource)
			if err == nil {
				if controllerutil.ContainsFinalizer(resource, vlanFinalizer) {
					controllerutil.RemoveFinalizer(resource, vlanFinalizer)
					Expect(k8sClient.Update(ctx, resource)).To(Succeed())
				}
				Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
			}

			// Clean up CiscoRouterConfig
			cfg := &ciscov1alpha1.CiscoRouterConfig{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: routerCfgName}, cfg); err == nil {
				Expect(k8sClient.Delete(ctx, cfg)).To(Succeed())
			}

			// Clean up Secret
			secret := &corev1.Secret{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: secretName, Namespace: secretNamespace}, secret); err == nil {
				Expect(k8sClient.Delete(ctx, secret)).To(Succeed())
			}
		})

		It("should add the finalizer on first reconcile", func() {
			reconciler := &CiscoVLANReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: vlanName},
			})
			Expect(err).NotTo(HaveOccurred())

			var updated ciscov1alpha1.CiscoVLAN
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: vlanName}, &updated)).To(Succeed())
			Expect(controllerutil.ContainsFinalizer(&updated, vlanFinalizer)).To(BeTrue())
		})

		It("should set status to Configuring then Error when router is unreachable", func() {
			reconciler := &CiscoVLANReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: vlanName},
			})
			Expect(err).NotTo(HaveOccurred())

			// Second reconcile tries to configure (and fails because router unreachable)
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: vlanName},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			var updated ciscov1alpha1.CiscoVLAN
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: vlanName}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("Failed to create subinterface"))
		})
	})

	Context("When reconciling a deleted resource", func() {
		It("should handle non-existent resource gracefully", func() {
			reconciler := &CiscoVLANReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: "non-existent-vlan"},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeZero())
		})
	})

	Context("parseCIDR helper", func() {
		It("should parse a valid CIDR and default gateway to first IP", func() {
			network, gw, mask, err := parseCIDR("172.16.10.0/24", "")
			Expect(err).NotTo(HaveOccurred())
			Expect(network).To(Equal("172.16.10.0"))
			Expect(gw).To(Equal("172.16.10.1"))
			Expect(mask).To(Equal("255.255.255.0"))
		})

		It("should use the provided gateway if specified", func() {
			network, gw, mask, err := parseCIDR("10.0.0.0/16", "10.0.0.254")
			Expect(err).NotTo(HaveOccurred())
			Expect(network).To(Equal("10.0.0.0"))
			Expect(gw).To(Equal("10.0.0.254"))
			Expect(mask).To(Equal("255.255.0.0"))
		})

		It("should return error for invalid CIDR", func() {
			_, _, _, err := parseCIDR("invalid-cidr", "")
			Expect(err).To(HaveOccurred())
		})
	})
})
