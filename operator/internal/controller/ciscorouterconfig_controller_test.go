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
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
)

var _ = Describe("CiscoRouterConfig Controller", func() {
	const (
		routerConfigName = "test-router-config"
		secretName       = "router-credentials"
		secretNamespace  = "default"
	)

	ctx := context.Background()

	Context("When reconciling a CiscoRouterConfig", func() {
		BeforeEach(func() {
			// Ensure the namespace exists
			ns := &corev1.Namespace{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: secretNamespace}, ns)
			if err != nil && errors.IsNotFound(err) {
				ns = &corev1.Namespace{
					ObjectMeta: metav1.ObjectMeta{Name: secretNamespace},
				}
				Expect(k8sClient.Create(ctx, ns)).To(Succeed())
			}
		})

		AfterEach(func() {
			// Clean up CiscoRouterConfig
			config := &ciscov1alpha1.CiscoRouterConfig{}
			err := k8sClient.Get(ctx, types.NamespacedName{Name: routerConfigName}, config)
			if err == nil {
				Expect(k8sClient.Delete(ctx, config)).To(Succeed())
			}

			// Clean up Secret
			secret := &corev1.Secret{}
			err = k8sClient.Get(ctx, types.NamespacedName{Name: secretName, Namespace: secretNamespace}, secret)
			if err == nil {
				Expect(k8sClient.Delete(ctx, secret)).To(Succeed())
			}
		})

		It("should handle missing credentials secret gracefully", func() {
			By("creating a CiscoRouterConfig without the referenced secret")
			config := &ciscov1alpha1.CiscoRouterConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name: routerConfigName,
				},
				Spec: ciscov1alpha1.CiscoRouterConfigSpec{
					Router: ciscov1alpha1.RouterConfig{
						Host: "192.168.200.1",
						Port: 44399,
						CredentialsSecret: ciscov1alpha1.CredentialsSecretRef{
							Name:      secretName,
							Namespace: secretNamespace,
						},
						TrunkInterface: "GigabitEthernet0/0/0",
					},
				},
			}
			Expect(k8sClient.Create(ctx, config)).To(Succeed())

			By("reconciling - should fail gracefully because secret doesn't exist")
			reconciler := &CiscoRouterConfigReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: routerConfigName},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			By("verifying status shows not connected")
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: routerConfigName}, config)).To(Succeed())
			Expect(config.Status.Connected).To(BeFalse())
			Expect(config.Status.Message).To(ContainSubstring("credentials secret"))
		})

		It("should attempt connection and report failure for unreachable router", func() {
			By("creating the credentials secret")
			secret := &corev1.Secret{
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

			By("creating a CiscoRouterConfig pointing to unreachable host")
			config := &ciscov1alpha1.CiscoRouterConfig{
				ObjectMeta: metav1.ObjectMeta{
					Name: routerConfigName,
				},
				Spec: ciscov1alpha1.CiscoRouterConfigSpec{
					Router: ciscov1alpha1.RouterConfig{
						Host: "127.0.0.1", // localhost, connection refused instantly
						Port: 44399,
						CredentialsSecret: ciscov1alpha1.CredentialsSecretRef{
							Name:      secretName,
							Namespace: secretNamespace,
						},
						TrunkInterface: "GigabitEthernet0/0/0",
					},
					Reconciliation: ciscov1alpha1.ReconciliationConfig{
						IntervalMinutes: 1,
					},
				},
			}
			Expect(k8sClient.Create(ctx, config)).To(Succeed())

			By("reconciling - should fail because router is unreachable")
			reconciler := &CiscoRouterConfigReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: routerConfigName},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))

			By("verifying status shows connection failure")
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: routerConfigName}, config)).To(Succeed())
			Expect(config.Status.Connected).To(BeFalse())
			Expect(config.Status.Message).To(ContainSubstring("Connection failed"))
		})

		It("should handle deleted resource gracefully", func() {
			reconciler := &CiscoRouterConfigReconciler{
				Client: k8sClient,
				Scheme: k8sClient.Scheme(),
			}
			result, err := reconciler.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: "non-existent-config"},
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeZero())
		})
	})
})
