package install

import (
	"fmt"
	"testing"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	doguupgrade "github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/workloads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var scaleDownReleaseKey = client.ObjectKey{Namespace: "ecosystem", Name: "ldap"}

func newScaleDownTestDogu() *doguv3.Dogu {
	return &doguv3.Dogu{
		ObjectMeta: metav1.ObjectMeta{Name: "ldap", Namespace: "ecosystem"},
		Spec:       doguv3.DoguSpec{Name: "ldap", Version: "2.0.0"},
	}
}

func labelledDeployment(name string, replicas int32, labelSet map[string]string) appsv1.Deployment {
	return appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ecosystem", Labels: labelSet},
		Spec:       appsv1.DeploymentSpec{Replicas: ptr.To(replicas)},
	}
}

func labelledStatefulSet(name string, replicas int32, labelSet map[string]string) appsv1.StatefulSet {
	return appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ecosystem", Labels: labelSet},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(replicas)},
	}
}

func labelledDaemonSet(name string, labelSet map[string]string) appsv1.DaemonSet {
	return appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ecosystem", Labels: labelSet}}
}

// ldapWorkloads are the workloads of the dogu ldap: the server and its database are selected by "app=ldap", the exporter is not.
func ldapWorkloads() workloads.Workloads {
	return workloads.Workloads{
		Deployments:  []appsv1.Deployment{labelledDeployment("ldap", 1, map[string]string{"app": "ldap"}), labelledDeployment("ldap-exporter", 1, map[string]string{"app": "exporter"})},
		StatefulSets: []appsv1.StatefulSet{labelledStatefulSet("ldap-db", 1, map[string]string{"app": "ldap"})},
		DaemonSets:   []appsv1.DaemonSet{labelledDaemonSet("ldap-agent", map[string]string{"app": "ldap"})},
	}
}

// selectedLdapWorkloads are the workloads of ldapWorkloads that "app=ldap" selects, without the DaemonSet.
func selectedLdapWorkloads() workloads.Workloads {
	return workloads.Workloads{
		Deployments:  []appsv1.Deployment{labelledDeployment("ldap", 1, map[string]string{"app": "ldap"})},
		StatefulSets: []appsv1.StatefulSet{labelledStatefulSet("ldap-db", 1, map[string]string{"app": "ldap"})},
	}
}

// preparingUpgrade is an upgrade whose rollout has not been handed to Flux yet.
var preparingUpgrade = doguupgrade.Change{Kind: doguupgrade.Upgrade, Installed: "1.0.0", Target: "2.0.0"}

type scaleDownMocks struct {
	detector  *MockUpgradeDetector
	selectors *MockUpgradeScaleSelectors
	discovery *MockVolumeDiscovery
	scaler    *MockWorkloadScaler
	recorder  *MockEventRecorder
}

func newScaleDownMocks(t *testing.T) scaleDownMocks {
	return scaleDownMocks{
		detector:  NewMockUpgradeDetector(t),
		selectors: NewMockUpgradeScaleSelectors(t),
		discovery: NewMockVolumeDiscovery(t),
		scaler:    NewMockWorkloadScaler(t),
		recorder:  NewMockEventRecorder(t),
	}
}

func (m scaleDownMocks) step() *ScaleDownForUpgradeStep {
	return NewScaleDownForUpgradeStep(m.detector, m.selectors, m.discovery, m.scaler, m.recorder)
}

// preparing lets the mocks prepare an upgrade of the dogu with the given selectors and workloads.
func (m scaleDownMocks) preparing(dogu *doguv3.Dogu, selectors []labels.Selector, found workloads.Workloads) {
	m.detector.EXPECT().Detect(mock.Anything, dogu).Return(preparingUpgrade, nil)
	m.selectors.EXPECT().ScaleSelectors(mock.Anything, dogu).Return(selectors, nil)
	m.discovery.EXPECT().Workloads(mock.Anything, "ecosystem", "ldap").Return(found, nil)
}

func appSelector(t *testing.T, app string) []labels.Selector {
	t.Helper()
	selector, err := labels.Parse("app=" + app)
	require.NoError(t, err)
	return []labels.Selector{selector}
}

func TestScaleDownForUpgradeStep_Run(t *testing.T) {
	t.Run("does nothing for a paused dogu", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		dogu.Spec.PauseReconciliation = true

		got := newScaleDownMocks(t).step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("does nothing if no upgrade is prepared", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		mocks := newScaleDownMocks(t)
		mocks.detector.EXPECT().Detect(mock.Anything, dogu).Return(doguupgrade.Change{}, nil)

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("does nothing without selectors", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		mocks := newScaleDownMocks(t)
		mocks.detector.EXPECT().Detect(mock.Anything, dogu).Return(preparingUpgrade, nil)
		mocks.selectors.EXPECT().ScaleSelectors(mock.Anything, dogu).Return(nil, nil)

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("does nothing if no Deployment or StatefulSet of the dogu is selected", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		mocks := newScaleDownMocks(t)
		mocks.preparing(dogu, appSelector(t, "other"), ldapWorkloads())

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("scales the selected Deployments and StatefulSets of the dogu down and waits for them", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		mocks := newScaleDownMocks(t)
		mocks.preparing(dogu, appSelector(t, "ldap"), ldapWorkloads())
		mocks.scaler.EXPECT().ScaleDown(mock.Anything, scaleDownReleaseKey, selectedLdapWorkloads()).Return(workloads.ScalingDown, nil)
		mocks.recorder.EXPECT().Event(dogu, corev1.EventTypeNormal, ReasonScalingDownForUpgrade, "Scaling down 2 workloads before the upgrade")

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeScaleDown), got)
	})

	t.Run("waits without event while the Pods of scaled down workloads remain", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		scaled := ldapWorkloads()
		scaled.Deployments[0].Spec.Replicas = ptr.To[int32](0)
		scaled.StatefulSets[0].Spec.Replicas = ptr.To[int32](0)
		mocks := newScaleDownMocks(t)
		mocks.preparing(dogu, appSelector(t, "ldap"), scaled)
		mocks.scaler.EXPECT().ScaleDown(mock.Anything, scaleDownReleaseKey, mock.Anything).Return(workloads.ScalingDown, nil)

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeScaleDown), got)
	})

	t.Run("continues once the selected workloads are scaled down", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		scaled := ldapWorkloads()
		scaled.Deployments[0].Spec.Replicas = ptr.To[int32](0)
		scaled.StatefulSets[0].Spec.Replicas = ptr.To[int32](0)
		mocks := newScaleDownMocks(t)
		mocks.preparing(dogu, appSelector(t, "ldap"), scaled)
		mocks.scaler.EXPECT().ScaleDown(mock.Anything, scaleDownReleaseKey, mock.Anything).Return(workloads.ScaledDown, nil)

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	for _, state := range []workloads.ScaleState{workloads.WaitingForSuspension, workloads.WaitingForRelease} {
		t.Run(fmt.Sprintf("waits without event for the suspended release in scale state %d", state), func(t *testing.T) {
			dogu := newScaleDownTestDogu()
			mocks := newScaleDownMocks(t)
			mocks.preparing(dogu, appSelector(t, "ldap"), ldapWorkloads())
			mocks.scaler.EXPECT().ScaleDown(mock.Anything, scaleDownReleaseKey, mock.Anything).Return(state, nil)

			got := mocks.step().Run(t.Context(), dogu)

			assert.Equal(t, stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeSuspension), got)
		})
	}

	t.Run("aborts before scaling if the upgrade descriptor is invalid", func(t *testing.T) {
		dogu := newScaleDownTestDogu()
		mocks := newScaleDownMocks(t)
		mocks.detector.EXPECT().Detect(mock.Anything, dogu).Return(preparingUpgrade, nil)
		mocks.selectors.EXPECT().ScaleSelectors(mock.Anything, dogu).Return(nil, fmt.Errorf("%w: broken", doguupgrade.ErrInvalidDescriptor))

		got := mocks.step().Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Abort(ReasonInvalidUpgradeDescriptor, "invalid upgrade descriptor: broken"), got)
	})

	errorTests := []struct {
		name  string
		setup func(m scaleDownMocks, dogu *doguv3.Dogu)
	}{
		{name: "the version change cannot be detected", setup: func(m scaleDownMocks, dogu *doguv3.Dogu) {
			m.detector.EXPECT().Detect(mock.Anything, dogu).Return(doguupgrade.Change{}, assert.AnError)
		}},
		{name: "the selectors cannot be read", setup: func(m scaleDownMocks, dogu *doguv3.Dogu) {
			m.detector.EXPECT().Detect(mock.Anything, dogu).Return(preparingUpgrade, nil)
			m.selectors.EXPECT().ScaleSelectors(mock.Anything, dogu).Return(nil, assert.AnError)
		}},
		{name: "the workloads cannot be discovered", setup: func(m scaleDownMocks, dogu *doguv3.Dogu) {
			m.detector.EXPECT().Detect(mock.Anything, dogu).Return(preparingUpgrade, nil)
			m.selectors.EXPECT().ScaleSelectors(mock.Anything, dogu).Return(appSelector(t, "ldap"), nil)
			m.discovery.EXPECT().Workloads(mock.Anything, "ecosystem", "ldap").Return(workloads.Workloads{}, assert.AnError)
		}},
		{name: "the workloads cannot be scaled", setup: func(m scaleDownMocks, dogu *doguv3.Dogu) {
			m.preparing(dogu, appSelector(t, "ldap"), ldapWorkloads())
			m.scaler.EXPECT().ScaleDown(mock.Anything, scaleDownReleaseKey, mock.Anything).Return(workloads.ScalingDown, assert.AnError)
		}},
	}
	for _, tt := range errorTests {
		t.Run("requeues if "+tt.name, func(t *testing.T) {
			dogu := newScaleDownTestDogu()
			mocks := newScaleDownMocks(t)
			tt.setup(mocks, dogu)

			got := mocks.step().Run(t.Context(), dogu)

			require.ErrorIs(t, got.Err, assert.AnError)
			assert.Equal(t, doguv3.ReasonUpgrading, got.ReadyReason)
		})
	}
}
