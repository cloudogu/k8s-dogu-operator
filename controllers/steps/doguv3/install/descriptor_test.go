package install

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	doguv3lib "github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	v3beta1ac "github.com/cloudogu/k8s-dogu-lib/v3/applyconfiguration/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var nexusDescriptor = &doguv3lib.Descriptor{Name: "nexus", Version: "3.75.0-1", DoguNamespace: "official"}

// assertDescriptor asserts that the serialized descriptor parses to the expected one.
func assertDescriptor(t *testing.T, expected *doguv3lib.Descriptor, serialized string) bool {
	t.Helper()
	parsed, err := doguv3lib.Parse(serialized)
	return assert.NoError(t, err) && assert.Equal(t, expected, parsed)
}

func descriptorDogu() *v3beta1.Dogu {
	return &v3beta1.Dogu{
		Name: "nexus", Namespace: testNamespace,
		Spec: v3beta1.DoguSpec{Name: "nexus", Version: "3.75.0-1"},
	}
}

// newDescriptorFakeClient returns a fake client holding the dogu resource.
// Like the real client, it decodes the apply response into the apply configuration, so the step can take over the resource version.
func newDescriptorFakeClient(doguResource *v3beta1.Dogu, applyErr error) K8sClient {
	return fake.NewClientBuilder().
		WithScheme(testScheme).
		WithObjects(doguResource).
		WithStatusSubresource(&v3beta1.Dogu{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourceApply: func(ctx context.Context, c client.Client, subResource string, obj runtime.ApplyConfiguration, opts ...client.SubResourceApplyOption) error {
				if applyErr != nil {
					return applyErr
				}
				if err := c.SubResource(subResource).Apply(ctx, obj, opts...); err != nil {
					return err
				}
				applied := &v3beta1.Dogu{}
				if err := c.Get(ctx, client.ObjectKeyFromObject(doguResource), applied); err != nil {
					return err
				}
				obj.(*v3beta1ac.DoguApplyConfiguration).WithResourceVersion(applied.ResourceVersion)
				return nil
			},
		}).
		Build()
}

func persistedDogu(t *testing.T, k8sClient K8sClient, doguResource *v3beta1.Dogu) *v3beta1.Dogu {
	t.Helper()
	persisted := &v3beta1.Dogu{}
	require.NoError(t, k8sClient.Get(testCtx, client.ObjectKeyFromObject(doguResource), persisted))
	return persisted
}

func TestDescriptorStep_Run(t *testing.T) {
	t.Run("skip a paused dogu", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Spec.PauseReconciliation = true
		doguResource.Status.Descriptor = `{"Name":"nexus"}`
		k8sClient := newDescriptorFakeClient(doguResource, nil)

		result := NewDescriptorStep(newMockDescriptorSource(t), k8sClient).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, `{"Name":"nexus"}`, persistedDogu(t, k8sClient, doguResource).Status.Descriptor)
	})
	t.Run("write a changed descriptor via server-side apply and take over the resource version", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		k8sClient := newDescriptorFakeClient(doguResource, nil)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)

		result := NewDescriptorStep(source, k8sClient).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		persisted := persistedDogu(t, k8sClient, doguResource)
		assertDescriptor(t, nexusDescriptor, persisted.Status.Descriptor)
		assert.Equal(t, persisted.Status.Descriptor, doguResource.Status.Descriptor)
		assert.Equal(t, persisted.ResourceVersion, doguResource.ResourceVersion)
		// later status updates with the in-memory resource must not conflict
		require.NoError(t, k8sClient.Status().Update(testCtx, doguResource))
	})
	t.Run("do not write an unchanged descriptor", func(t *testing.T) {
		doguResource := descriptorDogu()
		current, err := json.Marshal(nexusDescriptor)
		require.NoError(t, err)
		doguResource.Status.Descriptor = string(current)
		k8sClient := newDescriptorFakeClient(doguResource, assert.AnError)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)

		result := NewDescriptorStep(source, k8sClient).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, string(current), persistedDogu(t, k8sClient, doguResource).Status.Descriptor)
	})
	t.Run("remove the old descriptor and requeue if it cannot be derived", func(t *testing.T) {
		doguResource := descriptorDogu()
		k8sClient := newDescriptorFakeClient(doguResource, nil)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nil, assert.AnError)
		step := NewDescriptorStep(source, k8sClient)
		// the old descriptor was written by the step, as in the cluster
		require.NoError(t, step.applyDescriptor(testCtx, doguResource, `{"Name":"nexus","Version":"3.74.0-1"}`))

		result := step.Run(testCtx, doguResource)

		assertDescriptorRequeue(t, result, "failed to derive descriptor: "+assert.AnError.Error())
		assert.Empty(t, doguResource.Status.Descriptor)
		assert.Empty(t, persistedDogu(t, k8sClient, doguResource).Status.Descriptor)
	})
	t.Run("requeue without a write if the descriptor cannot be derived and none is set", func(t *testing.T) {
		doguResource := descriptorDogu()
		k8sClient := newDescriptorFakeClient(doguResource, assert.AnError)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nil, assert.AnError)

		result := NewDescriptorStep(source, k8sClient).Run(testCtx, doguResource)

		assertDescriptorRequeue(t, result, "failed to derive descriptor: "+assert.AnError.Error())
		assert.Empty(t, persistedDogu(t, k8sClient, doguResource).Status.Descriptor)
	})
	t.Run("report both errors if the descriptor cannot be derived and the old one cannot be removed", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		writeErr := errors.New("write failed")
		k8sClient := newDescriptorFakeClient(doguResource, writeErr)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nil, assert.AnError)

		result := NewDescriptorStep(source, k8sClient).Run(testCtx, doguResource)

		assertDescriptorRequeue(t, result, "failed to derive descriptor: "+assert.AnError.Error())
		assert.ErrorIs(t, result.Err, writeErr)
		assert.ErrorContains(t, result.Err, "failed to update descriptor status: write failed")
	})
	t.Run("keep the old descriptor and requeue if it cannot be written", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		k8sClient := newDescriptorFakeClient(doguResource, assert.AnError)
		resourceVersion := doguResource.ResourceVersion
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)

		result := NewDescriptorStep(source, k8sClient).Run(testCtx, doguResource)

		assertDescriptorRequeue(t, result, "failed to update descriptor status: "+assert.AnError.Error())
		assert.Equal(t, `{"Name":"nexus","Version":"3.74.0-1"}`, doguResource.Status.Descriptor)
		assert.Equal(t, `{"Name":"nexus","Version":"3.74.0-1"}`, persistedDogu(t, k8sClient, doguResource).Status.Descriptor)
		assert.Equal(t, resourceVersion, doguResource.ResourceVersion)
	})
}

// assertDescriptorRequeue asserts that the step requeues the reconciliation with the given error.
func assertDescriptorRequeue(t *testing.T, result doguv3.StepResult, expectedErr string) {
	t.Helper()
	assert.ErrorContains(t, result.Err, expectedErr)
	assert.ErrorIs(t, result.Err, assert.AnError)
	assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
	assert.False(t, result.Continue)
}
