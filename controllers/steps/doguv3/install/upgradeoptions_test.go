package install

import (
	"testing"
	"time"

	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/upgrade"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestUpgradeOptionsModifier_Modify(t *testing.T) {
	newRelease := func() *fluxhelm.HelmRelease {
		return &fluxhelm.HelmRelease{Spec: fluxhelm.HelmReleaseSpec{Upgrade: &fluxhelm.Upgrade{}}}
	}

	t.Run("sets the helm timeout of the upgrade", func(t *testing.T) {
		reader := newMockHelmOptionsReader(t)
		reader.EXPECT().HelmOptions(mock.Anything, mock.Anything).Return(upgrade.HelmOptions{Timeout: 15 * time.Minute}, nil)
		release := newRelease()

		err := NewUpgradeOptionsModifier(reader).Modify(testCtx, testDoguResource.DeepCopy(), release)

		require.NoError(t, err)
		assert.Equal(t, &metav1.Duration{Duration: 15 * time.Minute}, release.Spec.Upgrade.Timeout)
	})

	t.Run("leaves the timeout unset without helm options", func(t *testing.T) {
		reader := newMockHelmOptionsReader(t)
		reader.EXPECT().HelmOptions(mock.Anything, mock.Anything).Return(upgrade.HelmOptions{}, nil)
		release := newRelease()

		err := NewUpgradeOptionsModifier(reader).Modify(testCtx, testDoguResource.DeepCopy(), release)

		require.NoError(t, err)
		assert.Nil(t, release.Spec.Upgrade.Timeout)
	})

	t.Run("fails if the helm options cannot be read", func(t *testing.T) {
		reader := newMockHelmOptionsReader(t)
		reader.EXPECT().HelmOptions(mock.Anything, mock.Anything).Return(upgrade.HelmOptions{}, assert.AnError)

		err := NewUpgradeOptionsModifier(reader).Modify(testCtx, testDoguResource.DeepCopy(), newRelease())

		require.ErrorIs(t, err, assert.AnError)
	})
}
