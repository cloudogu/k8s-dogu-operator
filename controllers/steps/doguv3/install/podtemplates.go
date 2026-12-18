package install

import (
	"fmt"
	"slices"

	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/fluxcd/pkg/apis/kustomize"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
)

// A label could change which pods a Service or NetworkPolicy selects, even outside this chart.
const doguPodAnnotation = "k8s.cloudogu.com/dogu-pod"

var managedWorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

func podAnnotationPostRenderer() flux.PostRenderer {
	patches := make([]kustomize.Patch, 0, len(managedWorkloadKinds))
	for _, kind := range managedWorkloadKinds {
		patches = append(patches, kustomize.Patch{
			Target: &kustomize.Selector{Group: "apps", Version: "v1", Kind: kind},
			Patch: fmt.Sprintf(`apiVersion: apps/v1
kind: %s
metadata:
  name: unused
spec:
  template:
    metadata:
      annotations:
        %s: "true"`, kind, doguPodAnnotation),
		})
	}
	return flux.PostRenderer{Kustomize: &flux.Kustomize{Patches: patches}}
}

func hasManagedPodTemplate(workload *unstructured.Unstructured) bool {
	return workload.GetAPIVersion() == "apps/v1" && slices.Contains(managedWorkloadKinds, workload.GetKind())
}

func validatePodTemplates(rendered []*unstructured.Unstructured) error {
	for _, workload := range rendered {
		if !hasManagedPodTemplate(workload) {
			continue
		}
		if err := validatePodTemplate(workload); err != nil {
			return fmt.Errorf("%s %q: %w", workload.GetKind(), workload.GetName(), err)
		}
	}
	return nil
}

func validatePodTemplate(workload *unstructured.Unstructured) error {
	value, found, err := unstructured.NestedString(workload.Object, "spec", "template", "metadata", "annotations", doguPodAnnotation)
	if err != nil {
		return err
	}
	if found && value != "true" {
		return fmt.Errorf(`pod annotation %s=%q conflicts with the operator's value "true"`, doguPodAnnotation, value)
	}

	podLabels, _, err := unstructured.NestedStringMap(workload.Object, "spec", "template", "metadata", "labels")
	if err != nil {
		return err
	}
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
		return fmt.Errorf("pod template labels do not match spec.selector")
	}
	return nil
}
