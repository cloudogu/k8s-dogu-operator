package install

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/config"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	fluxstate "github.com/cloudogu/k8s-dogu-operator/v3/internal/flux"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	fluxmeta "github.com/fluxcd/pkg/apis/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	releasecommon "helm.sh/helm/v4/pkg/release/common"
	sdk "helm.sh/helm/v4/pkg/release/v1"
	"helm.sh/helm/v4/pkg/storage"
	"helm.sh/helm/v4/pkg/storage/driver"
	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	kubernetesfake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const testAppVersion = "3.6.32"

func helmStatusScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	_ = v3beta1.AddToScheme(scheme)
	_ = fluxhelm.AddToScheme(scheme)
	return scheme
}

func TestNewHelmReleaseStatusStep(t *testing.T) {
	k8sClient := NewMockK8sClient(t)
	recorder := NewMockEventRecorder(t)

	step := NewHelmReleaseStatusStep(k8sClient, nil, &config.OperatorConfig{}, nil, recorder)

	assert.NotNil(t, step)
	assert.Equal(t, k8sClient, step.k8sClient)
	assert.Equal(t, recorder, step.eventRecorder)
}

func TestHelmReleaseStatusStep_Run(t *testing.T) {
	helmScheme := helmStatusScheme()

	release := &fluxhelm.HelmRelease{
		Namespace: testNamespace,
		Name:      testDoguName,
	}

	t.Run("should requeue if HelmRelease is not found", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(helmScheme).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), testDoguResource.DeepCopy())

		assert.Equal(t, defaultRequeueAfter, result.RequeueAfter)
		assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
		assert.Contains(t, result.ReadyMessage, "not found")
		assert.NoError(t, result.Err)
		assert.False(t, result.Continue)
	})

	t.Run("should requeue with error if HelmRelease cannot be fetched", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, client client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				return assert.AnError
			},
		}).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), testDoguResource.DeepCopy())

		require.Error(t, result.Err)
		assert.ErrorIs(t, result.Err, assert.AnError)
		assert.ErrorContains(t, result.Err, "failed to get HelmRelease")
		assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
		assert.False(t, result.Continue)
	})

	t.Run("should requeue while the release is installing", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithObjects(release.DeepCopy()).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), testDoguResource.DeepCopy())

		assert.Equal(t, defaultRequeueAfter, result.RequeueAfter)
		assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
		assert.NoError(t, result.Err)
		assert.False(t, result.Continue)
	})

	t.Run("should continue if the desired chart version is deployed and the dogu is healthy", func(t *testing.T) {
		deployed := release.DeepCopy()
		deployed.Generation = 1
		deployed.Status.ObservedGeneration = 1
		doguResource := testDoguResource.DeepCopy()
		doguResource.Status.Conditions = []metav1.Condition{healthyCondition(metav1.ConditionTrue, "all workloads are ready")}
		k8sClient, reader := prepareClientAndHelmReader(t, deployed, doguResource, "3.6.32")
		step := NewHelmReleaseStatusStep(k8sClient, nil, &config.OperatorConfig{}, reader, NewMockEventRecorder(t))

		result := step.Run(context.Background(), doguResource)

		assert.Equal(t, stepsv3.Continue(), result)

		finalDogu := &v3beta1.Dogu{}
		assert.NoError(t, k8sClient.Get(context.Background(), client.ObjectKeyFromObject(doguResource), finalDogu))
		assert.Equal(t, doguResource.Spec.Version, finalDogu.Status.InstalledVersion)
		assert.Equal(t, testAppVersion, finalDogu.Status.AppVersion)
	})
	t.Run("should clear the stopped flag once the release is resumed", func(t *testing.T) {
		doguResource := testDoguResource.DeepCopy()
		doguResource.Status.Stopped = true
		meta.SetStatusCondition(&doguResource.Status.Conditions, metav1.Condition{
			Type: v3beta1.ConditionStopped, Status: metav1.ConditionTrue, Reason: v3beta1.ReasonSucceeded,
		})
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithStatusSubresource(doguResource).
			WithObjects(release.DeepCopy(), doguResource.DeepCopy()).Build()
		require.NoError(t, c.Get(context.Background(), client.ObjectKeyFromObject(doguResource), doguResource))
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), doguResource)

		require.NoError(t, result.Err)
		assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
		persisted := &v3beta1.Dogu{}
		require.NoError(t, c.Get(context.Background(), client.ObjectKeyFromObject(doguResource), persisted))
		assert.False(t, persisted.Status.Stopped)
		stopped := meta.FindStatusCondition(persisted.Status.Conditions, v3beta1.ConditionStopped)
		require.NotNil(t, stopped)
		assert.Equal(t, metav1.ConditionFalse, stopped.Status)
		assert.Equal(t, v3beta1.ReasonStarting, stopped.Reason)
	})

	t.Run("should keep the stopped flag while the release is still suspended", func(t *testing.T) {
		suspended := release.DeepCopy()
		suspended.Spec.Suspend = true
		doguResource := testDoguResource.DeepCopy()
		doguResource.Status.Stopped = true
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithStatusSubresource(doguResource).
			WithObjects(suspended, doguResource.DeepCopy()).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), doguResource)

		require.NoError(t, result.Err)
		assert.Equal(t, v3beta1.ReasonStarting, result.ReadyReason)
		persisted := &v3beta1.Dogu{}
		require.NoError(t, c.Get(context.Background(), client.ObjectKeyFromObject(doguResource), persisted))
		assert.True(t, persisted.Status.Stopped)
	})

	t.Run("should requeue with error if the stopped flag cannot be cleared", func(t *testing.T) {
		doguResource := testDoguResource.DeepCopy()
		doguResource.Status.Stopped = true
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithStatusSubresource(doguResource).
			WithObjects(release.DeepCopy(), doguResource.DeepCopy()).
			WithInterceptorFuncs(interceptor.Funcs{
				SubResourceUpdate: func(ctx context.Context, client client.Client, subResourceName string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					return assert.AnError
				},
			}).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), doguResource)

		assert.ErrorIs(t, result.Err, assert.AnError)
		assert.Equal(t, v3beta1.ReasonStarting, result.ReadyReason)
		assert.False(t, result.Continue)
	})

	t.Run("should report pending installation during pause", func(t *testing.T) {
		doguResource := testDoguResource.DeepCopy()
		doguResource.Spec.PauseReconciliation = true
		c := fake.NewClientBuilder().WithScheme(helmScheme).WithStatusSubresource(doguResource).WithObjects(doguResource).Build()
		step := NewHelmReleaseStatusStep(c, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		result := step.Run(context.Background(), doguResource)

		assert.Equal(t, stepsv3.Continue(), result)
		require.Len(t, doguResource.Status.Conditions, 1)
		assert.Equal(t, v3beta1.ConditionUpdatePending, doguResource.Status.Conditions[0].Type)
		assert.Equal(t, metav1.ConditionTrue, doguResource.Status.Conditions[0].Status)
	})

	for _, tt := range []struct {
		name          string
		stopRequested bool
		stopCompleted bool
		suspended     bool
		wantReason    string
	}{
		{name: "running dogu waits for unsuspension", suspended: true, wantReason: v3beta1.ReasonStarting},
		{name: "requested stop waits for suspension", stopRequested: true, wantReason: v3beta1.ReasonStopping},
		{
			name:          "suspension alone does not confirm workload stop",
			stopRequested: true,
			suspended:     true,
			wantReason:    v3beta1.ReasonStarting,
		},
		{
			name:          "completed stop continues while suspended",
			stopRequested: true,
			stopCompleted: true,
			suspended:     true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dogu := testDoguResource.DeepCopy()
			dogu.Spec.Stopped = tt.stopRequested
			dogu.Status.Stopped = tt.stopCompleted
			suspendedRelease := release.DeepCopy()
			suspendedRelease.Spec.Suspend = tt.suspended
			k8s := fake.NewClientBuilder().WithScheme(helmScheme).WithStatusSubresource(dogu).
				WithObjects(dogu, suspendedRelease).Build()
			step := NewHelmReleaseStatusStep(k8s, nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

			result := step.Run(t.Context(), dogu)

			require.NoError(t, result.Err)
			if tt.wantReason == "" {
				assert.Equal(t, stepsv3.Continue(), result)
			} else {
				assert.False(t, result.Continue)
				assert.Equal(t, defaultRequeueAfter, result.RequeueAfter)
				assert.Equal(t, tt.wantReason, result.ReadyReason)
			}
		})
	}
}

func healthyCondition(status metav1.ConditionStatus, message string) metav1.Condition {
	return metav1.Condition{Type: v3beta1.ConditionHealthy, Status: status, Reason: "SomeReason", Message: message}
}

func TestHelmReleaseStatusStep_PendingChanges(t *testing.T) {
	const deployedManifest = `---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: scm
  labels:
    app: ces
    k8s.cloudogu.com/app: ces
    dogu.name: scm
    k8s.cloudogu.com/dogu.name: scm
    app.kubernetes.io/name: scm
    app.kubernetes.io/version: 2.0.0
    app.kubernetes.io/part-of: ces
spec:
  template:
    metadata:
      annotations:
        k8s.cloudogu.com/dogu-pod: "true"
      labels:
        app: chart-label
`

	tests := []struct {
		name           string
		change         func(*v3beta1.Dogu, *fluxhelm.HelmRelease, *sdk.Release)
		missingStorage bool
		resolveError   bool
		wantPending    bool
		wantRetry      bool
		wantError      string
	}{
		{name: "matching prepared and deployed inputs"},
		{
			name: "chart version has not been deployed",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Status.History[0].ChartVersion = "1.0.0"
			},
			wantPending: true,
		},
		{
			name: "release has no installation history",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Status.History = nil
			},
			wantPending: true,
		},
		{
			name: "prepared values differ from desired values",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.Values.Raw = []byte(`{"replicas":3}`)
			},
			wantPending: true,
		},
		{
			name: "prepared values match but deployed values are outdated",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				stored.Config["replicas"] = 3
			},
			wantPending: true,
		},
		{
			name: "numeric strings are not equivalent to numeric values",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				stored.Config["replicas"] = "2"
			},
			wantPending: true,
		},
		{
			name: "chart reference differs",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.ChartRef.Name = "other-source"
			},
			wantPending: true,
		},
		{
			name: "schema validation policy differs",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.Install.DisableSchemaValidation = true
			},
			wantPending: true,
		},
		{
			name: "prepared metadata differs",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.CommonMetadata.Labels[v3beta1.DoguLabelName] = "other-dogu"
			},
			wantPending: true,
		},
		{
			name: "prepared release is missing the workload post-renderer",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.PostRenderers = nil
			},
			wantPending: true,
		},
		{
			name: "a legacy dogu.name pod label cannot stand in for the new annotation",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				stored.Manifest = strings.Replace(deployedManifest, `      annotations:
        k8s.cloudogu.com/dogu-pod: "true"
      labels:`, `      labels:
        dogu.name: scm`, 1)
			},
			wantPending: true,
		},
		{
			name: "stored deployment is up to date but the daemonset has the wrong pod annotation",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				daemonSet := strings.Replace(deployedManifest, "kind: Deployment", "kind: DaemonSet", 1)
				stored.Manifest += strings.Replace(daemonSet, `k8s.cloudogu.com/dogu-pod: "true"`, `k8s.cloudogu.com/dogu-pod: "false"`, 1)
			},
			wantPending: true,
		},
		{
			name: "every stored resource must have the desired metadata",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				stored.Manifest += "\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: missing-labels\n"
			},
			wantPending: true,
		},
		{
			name: "invalid stored manifest prevents resetting pending",
			change: func(_ *v3beta1.Dogu, _ *fluxhelm.HelmRelease, stored *sdk.Release) {
				stored.Manifest = "apiVersion: ["
			},
			wantError: "failed to decode stored manifest for HelmRelease ecosystem/scm",
		},
		{
			name: "failed latest revision cannot confirm applied inputs",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Status.History[0].Status = string(releasecommon.StatusFailed)
			},
			wantRetry: true,
		},
		{
			name: "missing release confirmation prevents resetting pending",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Status.Conditions = nil
			},
			wantRetry: true,
		},
		{
			name: "acknowledged suspension permits a stale Reconciling condition",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				meta.SetStatusCondition(&release.Status.Conditions, metav1.Condition{
					Type: fluxmeta.ReconcilingCondition, Status: metav1.ConditionTrue, Reason: fluxmeta.ProgressingReason, ObservedGeneration: 7,
				})
			},
		},
		{
			name: "unacknowledged suspension still waits for reconciliation",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Status.ObservedGeneration = 7
				meta.SetStatusCondition(&release.Status.Conditions, metav1.Condition{
					Type: fluxmeta.ReconcilingCondition, Status: metav1.ConditionTrue, Reason: fluxmeta.ProgressingReason, ObservedGeneration: 7,
				})
			},
			wantRetry: true,
		},
		{
			name: "unsuspended release still waits for reconciliation",
			change: func(_ *v3beta1.Dogu, release *fluxhelm.HelmRelease, _ *sdk.Release) {
				release.Spec.Suspend = false
				meta.SetStatusCondition(&release.Status.Conditions, metav1.Condition{
					Type: fluxmeta.ReconcilingCondition, Status: metav1.ConditionTrue, Reason: fluxmeta.ProgressingReason, ObservedGeneration: 8,
				})
			},
			wantRetry: true,
		},
		{
			name: "known current-generation pending survives unavailable chart metadata",
			change: func(dogu *v3beta1.Dogu, _ *fluxhelm.HelmRelease, _ *sdk.Release) {
				meta.SetStatusCondition(&dogu.Status.Conditions, metav1.Condition{
					Type: v3beta1.ConditionUpdatePending, Status: metav1.ConditionTrue,
					Reason: v3beta1.ReasonReconciliationPaused, ObservedGeneration: dogu.Generation,
				})
			},
			resolveError: true,
			wantPending:  true,
		},
		{
			name:           "missing stored revision reports an error",
			missingStorage: true,
			wantError:      "failed to read stored Helm release",
		},
		{
			name:         "unresolvable values report an error",
			resolveError: true,
			wantError:    assert.AnError.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			dogu := &v3beta1.Dogu{
				ObjectMeta: metav1.ObjectMeta{Name: "scm", Namespace: "ecosystem", Generation: 4},
				Spec:       v3beta1.DoguSpec{Name: "scm", Version: "2.0.0", PauseReconciliation: true},
			}

			release := &fluxhelm.HelmRelease{ObjectMeta: metav1.ObjectMeta{Name: dogu.Spec.Name, Namespace: dogu.Namespace, Generation: 8}}
			configureHelmRelease(release, dogu, &apiext.JSON{Raw: []byte(`{"replicas":2}`)}, &metav1.Duration{}, &metav1.Duration{})
			release.Status = fluxhelm.HelmReleaseStatus{
				ObservedGeneration: 8,
				History:            fluxhelm.Snapshots{{Name: "installed-scm", Version: 3, ChartVersion: "2.0.0+artifact-digest", Status: "deployed"}},
				Conditions:         []metav1.Condition{{Type: fluxhelm.ReleasedCondition, Status: metav1.ConditionTrue, Reason: "UpgradeSucceeded"}},
			}

			storedRelease := &sdk.Release{
				Name:      release.Status.History[0].Name,
				Namespace: dogu.Namespace,
				Version:   release.Status.History[0].Version,
				Info:      &sdk.Info{Status: releasecommon.StatusDeployed},
				Config:    map[string]any{"replicas": 2},
				Manifest:  deployedManifest,
			}
			if tt.change != nil {
				tt.change(dogu, release, storedRelease)
			}

			k8sClient := fake.NewClientBuilder().WithScheme(helmStatusScheme()).WithStatusSubresource(dogu).
				WithObjects(dogu, release).Build()
			helmClient := kubernetesfake.NewClientset()
			if !tt.missingStorage {
				require.NoError(t, storage.Init(driver.NewSecrets(helmClient.CoreV1().Secrets(dogu.Namespace))).Create(storedRelease))
			}

			resolver := newMockValuesResolver(t)
			if tt.resolveError {
				resolver.EXPECT().Resolve(mock.Anything, mock.Anything).Return(nil, assert.AnError).Maybe()
			} else {
				resolver.EXPECT().Resolve(mock.Anything, mock.Anything).Return(values.Values{"replicas": 2}, nil).Maybe()
			}
			step := NewHelmReleaseStatusStep(k8sClient, resolver, &config.OperatorConfig{},
				fluxstate.NewHelmReleaseReader(k8sClient, helmClient), NewMockEventRecorder(t))

			result := step.Run(ctx, dogu)

			if tt.wantError != "" {
				require.ErrorContains(t, result.Err, tt.wantError)
				assert.False(t, result.Continue)
				return
			}
			require.NoError(t, result.Err)
			if tt.wantRetry {
				assert.False(t, result.Continue)
				assert.Equal(t, defaultRequeueAfter, result.RequeueAfter)
				assert.Equal(t, v3beta1.ReasonInstalling, result.ReadyReason)
			} else {
				assert.Equal(t, stepsv3.Continue(), result)
			}

			require.NoError(t, k8sClient.Get(ctx, client.ObjectKeyFromObject(dogu), dogu))
			pending := meta.FindStatusCondition(dogu.Status.Conditions, v3beta1.ConditionUpdatePending)
			if tt.wantPending {
				require.NotNil(t, pending)
				assert.Equal(t, metav1.ConditionTrue, pending.Status)
				assert.Equal(t, dogu.Generation, pending.ObservedGeneration)
				assert.Equal(t, v3beta1.ReasonReconciliationPaused, pending.Reason)
			} else {
				assert.Nil(t, pending, "this step must not write False or report an unproven difference")
			}
		})
	}
}

func TestHelmReleaseStatusStep_stepResultForRelease(t *testing.T) {
	tests := []struct {
		name  string
		state fluxstate.ReleaseState
		want  stepsv3.StepResult
	}{
		{name: "chart unavailable", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseChartUnavailable, Message: "msg"}, want: stepsv3.Abort(v3beta1.ReasonInstallFailed, "msg")},
		{name: "installing", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseInstalling, Message: "msg"}, want: stepsv3.RequeueAfter(defaultRequeueAfter, v3beta1.ReasonInstalling, "msg")},
		{name: "upgrading", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseUpgrading, Message: "msg", EverDeployed: true}, want: stepsv3.RequeueAfter(defaultRequeueAfter, v3beta1.ReasonUpgrading, "msg")},
		{name: "install failed", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseInstallFailed, Message: "msg"}, want: stepsv3.Abort(v3beta1.ReasonInstallFailed, "msg")},
		{name: "upgrade failed", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseUpgradeFailed, Message: "msg", EverDeployed: true}, want: stepsv3.Abort(v3beta1.ReasonUpgradeFailed, "msg")},
		{name: "status update failed", state: fluxstate.ReleaseState{Phase: fluxstate.PhaseDeployed, Message: "msg"}, want: stepsv3.RequeueAfter(defaultRequeueAfter, v3beta1.ReasonInstalling, "error")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := newMockReleaseReader(t)
			reader.EXPECT().StoredRelease(mock.Anything).Maybe().Return(nil, fmt.Errorf("error"))
			step := NewHelmReleaseStatusStep(NewMockK8sClient(t), nil, &config.OperatorConfig{}, reader, NewMockEventRecorder(t))

			got := step.stepResultForRelease(testCtx, tt.state, testDoguResource.DeepCopy(), nil)

			assert.Equal(t, tt.want, got)
		})
	}

	deployedTests := []struct {
		name         string
		everDeployed bool
		stopped      bool
		conditions   []metav1.Condition
		want         stepsv3.StepResult
	}{
		{
			name:       "deployed and healthy",
			conditions: []metav1.Condition{healthyCondition(metav1.ConditionTrue, "all workloads are ready")},
			want:       stepsv3.Continue(),
		},
		{
			name:       "deployed but not healthy",
			conditions: []metav1.Condition{healthyCondition(metav1.ConditionFalse, "deployment ldap is not ready")},
			want:       stepsv3.RequeueAfter(longWaitRequeueAfter, v3beta1.ReasonInstalling, "deployment ldap is not ready"),
		},
		{
			name:         "upgrade deployed but not healthy",
			everDeployed: true,
			conditions:   []metav1.Condition{healthyCondition(metav1.ConditionFalse, "deployment ldap is not ready")},
			want:         stepsv3.RequeueAfter(longWaitRequeueAfter, v3beta1.ReasonUpgrading, "deployment ldap is not ready"),
		},
		{
			name:       "deployed but health unknown",
			conditions: []metav1.Condition{healthyCondition(metav1.ConditionUnknown, "operator shut down")},
			want:       stepsv3.RequeueAfter(longWaitRequeueAfter, v3beta1.ReasonInstalling, "operator shut down"),
		},
		{
			name: "deployed but Healthy condition missing",
			want: stepsv3.RequeueAfter(longWaitRequeueAfter, v3beta1.ReasonInstalling, "Waiting for the health check of the dogu"),
		},
		{
			name:       "deployed and stopped is ready",
			stopped:    true,
			conditions: []metav1.Condition{healthyCondition(metav1.ConditionTrue, "all workloads are ready")},
			want:       stepsv3.Continue(),
		},
	}

	for _, tt := range deployedTests {
		t.Run(tt.name, func(t *testing.T) {
			doguResource := testDoguResource.DeepCopy()
			doguResource.Spec.Stopped = tt.stopped
			doguResource.Status.Conditions = tt.conditions
			release := &fluxhelm.HelmRelease{
				Namespace: testNamespace,
				Name:      testDoguName,
			}
			k8sClient, releaseReader := prepareClientAndHelmReader(t, release, doguResource, testAppVersion)
			step := NewHelmReleaseStatusStep(k8sClient, nil, &config.OperatorConfig{}, releaseReader, NewMockEventRecorder(t))
			state := fluxstate.ReleaseState{Phase: fluxstate.PhaseDeployed, EverDeployed: tt.everDeployed}

			got := step.stepResultForRelease(testCtx, state, doguResource, release)

			assert.Equal(t, tt.want, got)

			doguResult := &v3beta1.Dogu{}
			assert.NoError(t, k8sClient.Get(testCtx, types.NamespacedName{Name: testDoguName, Namespace: testNamespace}, doguResult))
			assert.Equal(t, testVersion, doguResult.Status.InstalledVersion)
			assert.Equal(t, testAppVersion, doguResult.Status.AppVersion)
		})
	}

	t.Run("unknown phase", func(t *testing.T) {
		step := NewHelmReleaseStatusStep(NewMockK8sClient(t), nil, &config.OperatorConfig{}, nil, NewMockEventRecorder(t))

		got := step.stepResultForRelease(testCtx, fluxstate.ReleaseState{Phase: "Unknown"}, testDoguResource.DeepCopy(), nil)

		assert.ErrorContains(t, got.Err, `unknown release phase "Unknown"`)
		assert.Equal(t, v3beta1.ReasonInstalling, got.ReadyReason)
		assert.False(t, got.Continue)
	})
}

func TestHelmReleaseStatusStep_updateStatus(t *testing.T) {

	tests := []struct {
		name           string
		dogu           *v3beta1.Dogu
		release        *sdk.Release
		readerError    error
		wantMsg        string
		expectedStatus v3beta1.DoguStatus
	}{
		{
			name:           "return error, if reader returns error",
			dogu:           &v3beta1.Dogu{Name: "dogu"},
			readerError:    fmt.Errorf("readerError"),
			wantMsg:        "readerError",
			expectedStatus: v3beta1.DoguStatus{},
		},
		{
			name:           "return error, if no stored release is found",
			dogu:           &v3beta1.Dogu{Name: "dogu"},
			wantMsg:        "release dogu not found",
			expectedStatus: v3beta1.DoguStatus{},
		},
		{
			name:           "return error, if stored release contains no chart",
			dogu:           &v3beta1.Dogu{Name: "dogu"},
			release:        &sdk.Release{Name: "dogu"},
			wantMsg:        "release dogu contains no chart",
			expectedStatus: v3beta1.DoguStatus{},
		},
		{
			name:           "return error, if stored release's chart is lacking metadata",
			dogu:           &v3beta1.Dogu{Name: "dogu"},
			release:        &sdk.Release{Name: "dogu", Chart: &chart.Chart{}},
			wantMsg:        "chart of release dogu contains no metadata",
			expectedStatus: v3beta1.DoguStatus{},
		},
		{
			name:           "update dogu status if all data is available",
			dogu:           &v3beta1.Dogu{Name: "dogu"},
			release:        &sdk.Release{Name: "dogu", Chart: &chart.Chart{Metadata: &chart.Metadata{Version: "1.0.0+43bcd", AppVersion: "1.2.3"}}},
			expectedStatus: v3beta1.DoguStatus{InstalledVersion: "1.0.0", AppVersion: "1.2.3", Status: v3beta1.DoguStatusV3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			fakeClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(tt.dogu).WithStatusSubresource(tt.dogu).Build()
			reader := newMockReleaseReader(t)
			reader.EXPECT().StoredRelease(mock.Anything).Return(tt.release, tt.readerError)
			step := NewHelmReleaseStatusStep(fakeClient, nil, &config.OperatorConfig{}, reader, NewMockEventRecorder(t))

			err := step.updateStatus(t.Context(), tt.dogu, &fluxhelm.HelmRelease{Name: tt.dogu.Name})
			if tt.wantMsg == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantMsg)
			}

			assert.Equal(t, tt.expectedStatus.InstalledVersion, tt.dogu.Status.InstalledVersion)
			assert.Equal(t, tt.expectedStatus.AppVersion, tt.dogu.Status.AppVersion)
			assert.Equal(t, tt.expectedStatus.Status, tt.dogu.Status.Status)
		})
	}
}

func prepareClientAndHelmReader(t *testing.T, release *fluxhelm.HelmRelease, dogu *v3beta1.Dogu, appVersion string) (client.WithWatch, *fluxstate.HelmReleaseReader) {
	t.Helper()
	release.Status.History = fluxhelm.Snapshots{{Version: 1, Status: "deployed", ChartVersion: dogu.Spec.Version + "+ebb48ffcdce3"}}
	configureHelmRelease(release, dogu, &apiext.JSON{Raw: []byte(`{"replicas":2}`)}, &metav1.Duration{}, &metav1.Duration{})
	storedRelease := &sdk.Release{
		Name:      release.Status.History[0].Name,
		Namespace: dogu.Namespace,
		Version:   release.Status.History[0].Version,
		Info:      &sdk.Info{Status: releasecommon.StatusDeployed},
		Config:    map[string]any{"replicas": 2},
		Chart: &chart.Chart{
			Metadata: &chart.Metadata{Version: dogu.Spec.Version, AppVersion: appVersion},
		},
	}
	helmClient := kubernetesfake.NewClientset()
	assert.NoError(t, storage.Init(driver.NewSecrets(helmClient.CoreV1().Secrets(dogu.Namespace))).Create(storedRelease))
	k8sClient := fake.NewClientBuilder().WithScheme(helmStatusScheme()).WithStatusSubresource(dogu).
		WithObjects(dogu, release).Build()

	return k8sClient, fluxstate.NewHelmReleaseReader(k8sClient, helmClient)
}
