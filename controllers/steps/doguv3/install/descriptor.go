package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	v3beta1ac "github.com/cloudogu/k8s-dogu-lib/v3/applyconfiguration/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const descriptorFieldOwner = "k8s-dogu-operator-descriptor-step"

// DescriptorStep reports the descriptor of the installed dogu version in status.descriptor.
// If the descriptor cannot be derived, the step removes the previous one, so that no outdated descriptor remains in the status.
// A failure requeues the reconciliation and shows up in the ready condition until the descriptor is written.
type DescriptorStep struct {
	source    descriptorSource
	k8sClient K8sClient
}

func NewDescriptorStep(source descriptorSource, k8sClient K8sClient) *DescriptorStep {
	return &DescriptorStep{
		source:    source,
		k8sClient: k8sClient,
	}
}

func (ds *DescriptorStep) Run(ctx context.Context, doguResource *v3beta1.Dogu) stepsv3.StepResult {
	if doguResource.Spec.PauseReconciliation {
		return stepsv3.Continue()
	}

	if err := ds.updateDescriptor(ctx, doguResource); err != nil {
		return stepsv3.RequeueWithError(err, v3beta1.ReasonInstalling)
	}

	return stepsv3.Continue()
}

// updateDescriptor writes status.descriptor if the descriptor of the dogu changed.
func (ds *DescriptorStep) updateDescriptor(ctx context.Context, doguResource *v3beta1.Dogu) error {
	descriptor, err := ds.source.Descriptor(ctx, doguResource)
	if err != nil {
		err = fmt.Errorf("failed to derive descriptor: %w", err)
		return errors.Join(err, ds.removeDescriptor(ctx, doguResource))
	}

	serialized, err := json.Marshal(descriptor)
	if err != nil {
		err = fmt.Errorf("failed to serialize descriptor: %w", err)
		return errors.Join(err, ds.removeDescriptor(ctx, doguResource))
	}

	if string(serialized) == doguResource.Status.Descriptor {
		return nil
	}

	return ds.applyDescriptor(ctx, doguResource, string(serialized))
}

// removeDescriptor clears status.descriptor.
func (ds *DescriptorStep) removeDescriptor(ctx context.Context, doguResource *v3beta1.Dogu) error {
	if doguResource.Status.Descriptor == "" {
		return nil
	}

	return ds.applyDescriptor(ctx, doguResource, "")
}

// applyDescriptor owns status.descriptor via server-side apply, so it does not conflict with other status writers.
func (ds *DescriptorStep) applyDescriptor(ctx context.Context, doguResource *v3beta1.Dogu, descriptor string) error {
	doguConfiguration := v3beta1ac.Dogu(doguResource.Name, doguResource.Namespace).
		WithStatus(v3beta1ac.DoguStatus().WithDescriptor(descriptor))

	if err := ds.k8sClient.Status().Apply(ctx, doguConfiguration, client.FieldOwner(descriptorFieldOwner), client.ForceOwnership); err != nil {
		return fmt.Errorf("failed to update descriptor status: %w", err)
	}

	// SSA does not update the resource -> we have to do it so that later update calls do not get conflicts
	doguResource.Status.Descriptor = descriptor
	if doguConfiguration.ResourceVersion != nil {
		doguResource.ResourceVersion = *doguConfiguration.ResourceVersion
	}
	return nil
}
