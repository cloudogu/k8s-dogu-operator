package install

import (
	"context"
	"encoding/json"
	"testing"

	doguv3lib "github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	v3beta1ac "github.com/cloudogu/k8s-dogu-lib/v3/applyconfiguration/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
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
		ObjectMeta: metav1.ObjectMeta{Name: "nexus", Namespace: testNamespace, ResourceVersion: "1"},
		Spec:       v3beta1.DoguSpec{Name: "nexus", Version: "3.75.0-1"},
	}
}

func TestDescriptorStep_Run(t *testing.T) {
	t.Run("skip a paused dogu", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Spec.PauseReconciliation = true
		doguResource.Status.Descriptor = `{"Name":"nexus"}`

		result := NewDescriptorStep(newMockDescriptorSource(t), NewMockK8sClient(t), NewMockEventRecorder(t)).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, `{"Name":"nexus"}`, doguResource.Status.Descriptor)
	})
	t.Run("write a changed descriptor via server-side apply and take over the resource version", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)
		statusWriter := NewMockSubResourceWriter(t)
		statusWriter.EXPECT().Apply(testCtx, mock.MatchedBy(func(configuration *v3beta1ac.DoguApplyConfiguration) bool {
			return *configuration.Name == "nexus" && *configuration.Namespace == testNamespace &&
				assertDescriptor(t, nexusDescriptor, *configuration.Status.Descriptor) &&
				configuration.Status.Conditions == nil && configuration.Status.VolumeStatus == nil
		}), client.FieldOwner("k8s-dogu-operator-descriptor-step"), client.ForceOwnership).
			Run(func(_ context.Context, obj runtime.ApplyConfiguration, _ ...client.SubResourceApplyOption) {
				obj.(*v3beta1ac.DoguApplyConfiguration).ResourceVersion = ptr.To("2")
			}).Return(nil)
		k8sClient := NewMockK8sClient(t)
		k8sClient.EXPECT().Status().Return(statusWriter)

		result := NewDescriptorStep(source, k8sClient, NewMockEventRecorder(t)).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assertDescriptor(t, nexusDescriptor, doguResource.Status.Descriptor)
		assert.Equal(t, "2", doguResource.ResourceVersion)
	})
	t.Run("do not write an unchanged descriptor", func(t *testing.T) {
		doguResource := descriptorDogu()
		current, err := json.Marshal(nexusDescriptor)
		require.NoError(t, err)
		doguResource.Status.Descriptor = string(current)
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)

		result := NewDescriptorStep(source, NewMockK8sClient(t), NewMockEventRecorder(t)).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, "1", doguResource.ResourceVersion)
	})
	t.Run("keep the old descriptor and report a warning event if it cannot be derived", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nil, assert.AnError)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, corev1.EventTypeWarning, eventDescriptorFailed,
			"failed to derive descriptor: "+assert.AnError.Error()).Return()

		result := NewDescriptorStep(source, NewMockK8sClient(t), recorder).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, `{"Name":"nexus","Version":"3.74.0-1"}`, doguResource.Status.Descriptor)
	})
	t.Run("keep the old descriptor and report a warning event if it cannot be written", func(t *testing.T) {
		doguResource := descriptorDogu()
		doguResource.Status.Descriptor = `{"Name":"nexus","Version":"3.74.0-1"}`
		source := newMockDescriptorSource(t)
		source.EXPECT().Descriptor(testCtx, doguResource).Return(nexusDescriptor, nil)
		statusWriter := NewMockSubResourceWriter(t)
		statusWriter.EXPECT().Apply(testCtx, mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)
		k8sClient := NewMockK8sClient(t)
		k8sClient.EXPECT().Status().Return(statusWriter)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, corev1.EventTypeWarning, eventDescriptorFailed,
			"failed to update descriptor status: "+assert.AnError.Error()).Return()

		result := NewDescriptorStep(source, k8sClient, recorder).Run(testCtx, doguResource)

		assert.Equal(t, doguv3.Continue(), result)
		assert.Equal(t, `{"Name":"nexus","Version":"3.74.0-1"}`, doguResource.Status.Descriptor)
		assert.Equal(t, "1", doguResource.ResourceVersion)
	})
}
