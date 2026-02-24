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

package webhook

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
)

func newScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = corev1.AddToScheme(s)
	_ = ciscov1alpha1.AddToScheme(s)
	return s
}

func podJSON(annotations map[string]string) []byte {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "test-pod",
			Namespace:   "demo",
			Annotations: annotations,
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:  "test",
				Image: "busybox",
			}},
		},
	}
	data, _ := json.Marshal(pod)
	return data
}

func TestHandle_NoAnnotation(t *testing.T) {
	scheme := newScheme()
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	wh := &PodVLANWebhook{
		Client:    fakeClient,
		Namespace: "cisco-operator-system",
	}

	raw := podJSON(nil)
	req := admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Object: runtime.RawExtension{Raw: raw},
		},
	}

	resp := wh.Handle(context.Background(), req)
	if !resp.Allowed {
		t.Errorf("expected Allowed for pod without annotation, got denied: %s", resp.Result.Message)
	}
}

func TestHandle_VLANNotFound(t *testing.T) {
	scheme := newScheme()
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).Build()

	wh := &PodVLANWebhook{
		Client:    fakeClient,
		Namespace: "cisco-operator-system",
	}

	raw := podJSON(map[string]string{VLANAnnotation: "vlan-10"})
	req := admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Object: runtime.RawExtension{Raw: raw},
		},
	}

	resp := wh.Handle(context.Background(), req)
	if resp.Allowed {
		t.Error("expected Denied when CiscoVLAN not found")
	}
	if resp.Result.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", resp.Result.Code)
	}
}

func TestHandle_VLANNotActive(t *testing.T) {
	scheme := newScheme()
	vlan := &ciscov1alpha1.CiscoVLAN{
		ObjectMeta: metav1.ObjectMeta{Name: "vlan-10"},
		Spec: ciscov1alpha1.CiscoVLANSpec{
			VLANId: 10,
			CIDR:   "172.16.10.0/24",
			DHCPRange: ciscov1alpha1.DHCPRange{
				Start: "172.16.10.100",
				End:   "172.16.10.200",
			},
		},
		Status: ciscov1alpha1.CiscoVLANStatus{
			State: "Configuring",
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(vlan).
		WithStatusSubresource(vlan).Build()

	wh := &PodVLANWebhook{
		Client:    fakeClient,
		Namespace: "cisco-operator-system",
	}

	raw := podJSON(map[string]string{VLANAnnotation: "vlan-10"})
	req := admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Object: runtime.RawExtension{Raw: raw},
		},
	}

	resp := wh.Handle(context.Background(), req)
	if resp.Allowed {
		t.Error("expected Denied when CiscoVLAN not Active")
	}
}

func TestHandle_InjectMultusAnnotation(t *testing.T) {
	scheme := newScheme()
	vlan := &ciscov1alpha1.CiscoVLAN{
		ObjectMeta: metav1.ObjectMeta{Name: "vlan-10"},
		Spec: ciscov1alpha1.CiscoVLANSpec{
			VLANId: 10,
			CIDR:   "172.16.10.0/24",
			DHCPRange: ciscov1alpha1.DHCPRange{
				Start: "172.16.10.100",
				End:   "172.16.10.200",
			},
		},
		Status: ciscov1alpha1.CiscoVLANStatus{
			State: "Active",
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(vlan).
		WithStatusSubresource(vlan).Build()

	wh := &PodVLANWebhook{
		Client:    fakeClient,
		Namespace: "cisco-operator-system",
	}

	raw := podJSON(map[string]string{VLANAnnotation: "vlan-10"})
	req := admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Object: runtime.RawExtension{Raw: raw},
		},
	}

	resp := wh.Handle(context.Background(), req)
	if !resp.Allowed {
		t.Fatalf("expected Allowed, got denied: %s", resp.Result.Message)
	}

	// Verify patch contains the Multus annotation
	if len(resp.Patches) == 0 {
		t.Fatal("expected patches but got none")
	}

	found := false
	for _, patch := range resp.Patches {
		if patch.Path == "/metadata/annotations/k8s.v1.cni.cncf.io~1networks" {
			if patch.Value != "cisco-operator-system/vlan-10-net" {
				t.Errorf("unexpected Multus annotation value: %v", patch.Value)
			}
			found = true
		}
	}
	if !found {
		t.Error("Multus annotation patch not found in response")
	}
}

func TestHandle_SkipIfMultusAlreadyPresent(t *testing.T) {
	scheme := newScheme()
	vlan := &ciscov1alpha1.CiscoVLAN{
		ObjectMeta: metav1.ObjectMeta{Name: "vlan-10"},
		Spec: ciscov1alpha1.CiscoVLANSpec{
			VLANId: 10,
			CIDR:   "172.16.10.0/24",
			DHCPRange: ciscov1alpha1.DHCPRange{
				Start: "172.16.10.100",
				End:   "172.16.10.200",
			},
		},
		Status: ciscov1alpha1.CiscoVLANStatus{
			State: "Active",
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(vlan).
		WithStatusSubresource(vlan).Build()

	wh := &PodVLANWebhook{
		Client:    fakeClient,
		Namespace: "cisco-operator-system",
	}

	raw := podJSON(map[string]string{
		VLANAnnotation:   "vlan-10",
		MultusAnnotation: "custom-namespace/custom-net",
	})
	req := admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			Object: runtime.RawExtension{Raw: raw},
		},
	}

	resp := wh.Handle(context.Background(), req)
	if !resp.Allowed {
		t.Fatalf("expected Allowed, got denied: %s", resp.Result.Message)
	}

	// Should not have patches that modify the Multus annotation
	for _, patch := range resp.Patches {
		if patch.Path == "/metadata/annotations/k8s.v1.cni.cncf.io~1networks" {
			t.Error("should not patch Multus annotation when already present")
		}
	}
}
