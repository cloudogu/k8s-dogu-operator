package install

import (
	"fmt"
	"slices"

	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/fluxcd/pkg/apis/kustomize"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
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

func podAnnotation(workload *unstructured.Unstructured) (string, bool, error) {
	return unstructured.NestedString(workload.Object, "spec", "template", "metadata", "annotations", doguPodAnnotation)
}

func validatePodAnnotations(rendered []*unstructured.Unstructured) error {
	for _, workload := range rendered {
		if !hasManagedPodTemplate(workload) {
			continue
		}

		value, found, err := podAnnotation(workload)
		if err != nil {
			return fmt.Errorf("%s %q: %w", workload.GetKind(), workload.GetName(), err)
		}
		if found && value != "true" {
			return fmt.Errorf(`%s %q: pod annotation %s=%q conflicts with the operator's value "true"`, workload.GetKind(), workload.GetName(), doguPodAnnotation, value)
		}
	}
	return nil
}
