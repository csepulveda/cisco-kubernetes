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

var _ = Describe("VLANPolicy Controller", func() {
	const (
		policyName      = "test-policy"
		secretName      = "vpol-router-creds"
		secretNamespace = "default"
		routerCfgName   = "vpol-router-cfg"
	)

	ctx := context.Background()

	// Helper to create the required CiscoRouterConfig + Secret
	setupRouterConfig := func() {
		// Ensure namespace
		ns := &corev1.Namespace{}
		err := k8sClient.Get(ctx, types.NamespacedName{Name: secretNamespace}, ns)
		if errors.IsNotFound(err) {
			Expect(k8sClient.Create(ctx, &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: secretNamespace},
			})).To(Succeed())
		}

		// Create secret if needed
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

		// Create CiscoRouterConfig if needed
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
	}

	// Helper to clean up router config
	cleanupRouterConfig := func() {
		cfg := &ciscov1alpha1.CiscoRouterConfig{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: routerCfgName}, cfg); err == nil {
			Expect(k8sClient.Delete(ctx, cfg)).To(Succeed())
		}
		secret := &corev1.Secret{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: secretName, Namespace: secretNamespace}, secret); err == nil {
			Expect(k8sClient.Delete(ctx, secret)).To(Succeed())
		}
	}

	// Helper to clean up a policy
	cleanupPolicy := func(name string) {
		resource := &ciscov1alpha1.VLANPolicy{}
		err := k8sClient.Get(ctx, types.NamespacedName{Name: name}, resource)
		if err == nil {
			if controllerutil.ContainsFinalizer(resource, policyFinalizer) {
				controllerutil.RemoveFinalizer(resource, policyFinalizer)
				Expect(k8sClient.Update(ctx, resource)).To(Succeed())
			}
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		}
	}

	// Helper to clean up a VLAN
	cleanupVLAN := func(name string) {
		resource := &ciscov1alpha1.CiscoVLAN{}
		err := k8sClient.Get(ctx, types.NamespacedName{Name: name}, resource)
		if err == nil {
			if controllerutil.ContainsFinalizer(resource, vlanFinalizer) {
				controllerutil.RemoveFinalizer(resource, vlanFinalizer)
				Expect(k8sClient.Update(ctx, resource)).To(Succeed())
			}
			Expect(k8sClient.Delete(ctx, resource)).To(Succeed())
		}
	}

	Context("When no CiscoRouterConfig exists", func() {
		AfterEach(func() {
			cleanupPolicy(policyName)
		})

		It("should set status to Error when no router config exists", func() {
			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: policyName,
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-10",
					Destination: "vlan-20",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{5432}},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile: adds finalizer
			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: policyName}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("router"))
		})
	})

	Context("When CiscoRouterConfig exists", func() {
		BeforeEach(func() {
			setupRouterConfig()
		})

		AfterEach(func() {
			cleanupPolicy(policyName)
			cleanupPolicy("same-vlan-policy")
			cleanupVLAN("vlan-source")
			cleanupVLAN("vlan-dest")
			cleanupRouterConfig()
		})

		It("should add the finalizer on first reconcile", func() {
			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: policyName,
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-source",
					Destination: "vlan-dest",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{80}},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: policyName}, &updated)).To(Succeed())
			Expect(controllerutil.ContainsFinalizer(&updated, policyFinalizer)).To(BeTrue())
		})

		It("should reject policy where source equals destination", func() {
			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: "same-vlan-policy",
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-source",
					Destination: "vlan-source",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{80}},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: "same-vlan-policy"},
			})
			Expect(err).NotTo(HaveOccurred())

			// Second reconcile validates
			_, err = reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: "same-vlan-policy"},
			})
			Expect(err).NotTo(HaveOccurred())

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "same-vlan-policy"}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("must be different"))
		})

		It("should set Error when source VLAN does not exist", func() {
			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: policyName,
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-nonexistent",
					Destination: "vlan-dest",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{5432}},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())

			// Second reconcile validates
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: policyName}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("not found"))
		})

		It("should set Error when source VLAN exists but is not Active", func() {
			// Create source VLAN (will be in Pending state)
			sourceVLAN := &ciscov1alpha1.CiscoVLAN{
				ObjectMeta: metav1.ObjectMeta{
					Name: "vlan-source",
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
			err := k8sClient.Get(ctx, types.NamespacedName{Name: "vlan-source"}, &ciscov1alpha1.CiscoVLAN{})
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, sourceVLAN)).To(Succeed())
			}

			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: policyName,
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-source",
					Destination: "vlan-dest",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{5432}},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err = reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())

			// Second reconcile validates
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: policyName}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("not Active"))
		})

		It("should attempt to create ACLs when both VLANs are Active (fails on RESTCONF)", func() {
			// Create source VLAN and set it Active
			sourceVLAN := &ciscov1alpha1.CiscoVLAN{
				ObjectMeta: metav1.ObjectMeta{
					Name: "vlan-source",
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
			err := k8sClient.Get(ctx, types.NamespacedName{Name: "vlan-source"}, &ciscov1alpha1.CiscoVLAN{})
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, sourceVLAN)).To(Succeed())
			}
			// Set status to Active
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "vlan-source"}, sourceVLAN)).To(Succeed())
			sourceVLAN.Status.State = "Active"
			sourceVLAN.Status.RouterSubinterface = "GigabitEthernet0/0/0.10"
			Expect(k8sClient.Status().Update(ctx, sourceVLAN)).To(Succeed())

			// Create dest VLAN and set it Active
			destVLAN := &ciscov1alpha1.CiscoVLAN{
				ObjectMeta: metav1.ObjectMeta{
					Name: "vlan-dest",
				},
				Spec: ciscov1alpha1.CiscoVLANSpec{
					VLANId: 20,
					CIDR:   "172.16.20.0/24",
					DHCPRange: ciscov1alpha1.DHCPRange{
						Start: "172.16.20.100",
						End:   "172.16.20.200",
					},
				},
			}
			err = k8sClient.Get(ctx, types.NamespacedName{Name: "vlan-dest"}, &ciscov1alpha1.CiscoVLAN{})
			if errors.IsNotFound(err) {
				Expect(k8sClient.Create(ctx, destVLAN)).To(Succeed())
			}
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "vlan-dest"}, destVLAN)).To(Succeed())
			destVLAN.Status.State = "Active"
			destVLAN.Status.RouterSubinterface = "GigabitEthernet0/0/0.20"
			Expect(k8sClient.Status().Update(ctx, destVLAN)).To(Succeed())

			// Create policy
			policy := &ciscov1alpha1.VLANPolicy{
				ObjectMeta: metav1.ObjectMeta{
					Name: policyName,
				},
				Spec: ciscov1alpha1.VLANPolicySpec{
					Source:      "vlan-source",
					Destination: "vlan-dest",
					Rules: []ciscov1alpha1.PolicyRule{
						{Protocol: "tcp", Ports: []int{5432, 6379}},
						{Protocol: "icmp"},
					},
				},
			}
			Expect(k8sClient.Create(ctx, policy)).To(Succeed())

			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			// First reconcile adds finalizer
			_, err = reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())

			// Second reconcile: validation passes, tries to create ACLs (RESTCONF fails)
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: policyName},
			})
			Expect(err).NotTo(HaveOccurred())
			// Should requeue because RESTCONF call to unreachable router will fail
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			var updated ciscov1alpha1.VLANPolicy
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: policyName}, &updated)).To(Succeed())
			Expect(updated.Status.State).To(Equal("Error"))
			Expect(updated.Status.Message).To(ContainSubstring("ACL"))
		})
	})

	Context("When reconciling a deleted resource", func() {
		It("should handle non-existent resource gracefully", func() {
			reconciler := &VLANPolicyReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}

			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: "non-existent-policy"},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeZero())
		})
	})
})
