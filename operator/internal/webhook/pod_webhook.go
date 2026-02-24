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
	"fmt"
	"net/http"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	ciscov1alpha1 "github.com/cesarsepulveda/cisco-restconf-operator/api/v1alpha1"
)

const (
	VLANAnnotation   = "cisco.io/vlan"
	MultusAnnotation = "k8s.v1.cni.cncf.io/networks"
)

// PodVLANWebhook mutates pods with cisco.io/vlan annotation to inject
// the Multus network-attachment annotation automatically.
type PodVLANWebhook struct {
	Client    client.Client
	Namespace string // Operator namespace where NADs are created
}

// Handle processes admission requests for pods.
func (w *PodVLANWebhook) Handle(ctx context.Context, req admission.Request) admission.Response {
	log := logf.FromContext(ctx).WithName("pod-vlan-webhook")

	pod := &corev1.Pod{}
	if err := json.Unmarshal(req.Object.Raw, pod); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	vlanName, ok := pod.Annotations[VLANAnnotation]
	if !ok {
		return admission.Allowed("no cisco.io/vlan annotation")
	}

	// Validate CiscoVLAN exists and is Active
	var vlan ciscov1alpha1.CiscoVLAN
	if err := w.Client.Get(ctx, client.ObjectKey{Name: vlanName}, &vlan); err != nil {
		log.Error(err, "CiscoVLAN not found", "vlan", vlanName)
		return admission.Denied(fmt.Sprintf("CiscoVLAN %q not found", vlanName))
	}
	if vlan.Status.State != "Active" {
		return admission.Denied(fmt.Sprintf("CiscoVLAN %q not Active (state: %s)", vlanName, vlan.Status.State))
	}

	// Inject Multus annotation if not already present
	if _, hasMultus := pod.Annotations[MultusAnnotation]; !hasMultus {
		nadRef := fmt.Sprintf("%s/%s-net", w.Namespace, vlanName)
		if pod.Annotations == nil {
			pod.Annotations = make(map[string]string)
		}
		pod.Annotations[MultusAnnotation] = nadRef
		log.Info("injected Multus annotation", "pod", pod.Name, "nad", nadRef)
	}

	marshaledPod, err := json.Marshal(pod)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}
	return admission.PatchResponseFromRaw(req.Object.Raw, marshaledPod)
}
