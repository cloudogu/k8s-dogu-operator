package install

import (
	"fmt"
	"slices"

	doguv2 "github.com/cloudogu/k8s-dogu-lib/v3/api/v2"
	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/fluxcd/pkg/apis/kustomize"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
)

var podLabelWorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

func podLabelPostRenderer(doguName string) flux.PostRenderer {
	patches := make([]kustomize.Patch, 0, len(podLabelWorkloadKinds))
	for _, kind := range podLabelWorkloadKinds {
		patches = append(patches, kustomize.Patch{
			Target: &kustomize.Selector{Group: "apps", Version: "v1", Kind: kind},
			Patch: fmt.Sprintf(`apiVersion: apps/v1
kind: %s
metadata:
  name: unused
spec:
  template:
    metadata:
      labels:
        %s: %q`, kind, doguv2.DoguLabelName, doguName),
		})
	}
	return flux.PostRenderer{Kustomize: &flux.Kustomize{Patches: patches}}
}

func hasManagedPodTemplate(workload *unstructured.Unstructured) bool {
	return workload.GetAPIVersion() == "apps/v1" && slices.Contains(podLabelWorkloadKinds, workload.GetKind())
}

func validatePodLabels(rendered []*unstructured.Unstructured, doguName string) error {
	for _, workload := range rendered {
		if !hasManagedPodTemplate(workload) {
			continue
		}
		if err := validatePodTemplateLabel(workload, doguName); err != nil {
			return fmt.Errorf("%s %q: %w", workload.GetKind(), workload.GetName(), err)
		}
	}
	return nil
}

func validatePodTemplateLabel(workload *unstructured.Unstructured, doguName string) error {
	podLabels, _, err := unstructured.NestedStringMap(workload.Object, "spec", "template", "metadata", "labels")
	if err != nil {
		return err
	}
	// Services and network policies can depend on a label even when the workload selector does not.
	if value, found := podLabels[doguv2.DoguLabelName]; found && value != doguName {
		return fmt.Errorf("pod template sets %s=%q, but the operator reserves this label for %q; use a different key for chart selectors", doguv2.DoguLabelName, value, doguName)
	}
	if podLabels == nil {
		podLabels = map[string]string{}
	}
	podLabels[doguv2.DoguLabelName] = doguName

	selectorMap, _, err := unstructured.NestedMap(workload.Object, "spec", "selector")
	if err != nil {
		return err
	}
	var selectorSpec metav1.LabelSelector
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(selectorMap, &selectorSpec); err != nil {
		return fmt.Errorf("invalid workload selector: %w", err)
	}
	selector, err := metav1.LabelSelectorAsSelector(&selectorSpec)
	if err != nil {
		return fmt.Errorf("invalid workload selector: %w", err)
	}
	if !selector.Matches(labels.Set(podLabels)) {
		return fmt.Errorf("pod template labels would not match spec.selector after setting %s=%q; adjust the chart selector or pod template labels", doguv2.DoguLabelName, doguName)
	}
	return nil
}
