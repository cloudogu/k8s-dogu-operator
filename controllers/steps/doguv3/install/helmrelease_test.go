package install

import (
	"context"
	"fmt"
	"testing"
	"time"

	doguv2 "github.com/cloudogu/k8s-dogu-lib/v3/api/v2"
	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/config"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/resource"
	v3steps "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	values3 "github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	"github.com/fluxcd/pkg/apis/kustomize"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/yaml"
)

func Test_combineValues(t *testing.T) {
	t.Run("should serialize the resolved values", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		resolver := newMockValuesResolver(t)
		resolver.EXPECT().Resolve(testCtx, inputDogu).Return(values3.Values{"foo": "bar", "fqdn": "example.invalid", "logging": "error"}, nil)

		// when
		actual, err := combineValues(testCtx, inputDogu, resolver)

		// then
		require.NoError(t, err)
		assert.JSONEq(t, `{"foo":"bar","fqdn":"example.invalid","logging":"error"}`, string(actual.Raw))
	})

	t.Run("should fail to resolve the values", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		resolver := newMockValuesResolver(t)
		resolver.EXPECT().Resolve(testCtx, inputDogu).Return(nil, assert.AnError)

		// when
		_, err := combineValues(testCtx, inputDogu, resolver)

		// then
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("should fail to serialize the values", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		resolver := newMockValuesResolver(t)
		resolver.EXPECT().Resolve(testCtx, inputDogu).Return(values3.Values{"invalid": func() {}}, nil)

		// when
		_, err := combineValues(testCtx, inputDogu, resolver)

		// then
		require.ErrorContains(t, err, "failed to serialize dogu values")
	})
}

func Test_configureHelmRelease(t *testing.T) {

	tests := []struct {
		name            string
		existingRelease bool
		doguStopped     bool
		doguPaused      bool
		expectedSuspend bool
	}{
		{
			name:            "configure new helm release",
			existingRelease: false,
			doguStopped:     false,
			doguPaused:      false,
			expectedSuspend: false,
		},
		{
			name:            "configure existing helm release",
			existingRelease: true,
			doguStopped:     false,
			doguPaused:      false,
			expectedSuspend: false,
		},
		{
			name:            "configure new helm release for stopped dogu",
			existingRelease: false,
			doguStopped:     true,
			doguPaused:      false,
			expectedSuspend: true,
		},
		{
			name:            "configure new helm release for dogu with pausedReconciliation",
			existingRelease: false,
			doguStopped:     false,
			doguPaused:      true,
			expectedSuspend: true,
		},
		{
			name:            "configure existing release for stopped dogu",
			existingRelease: true,
			doguStopped:     true,
			doguPaused:      false,
			expectedSuspend: true,
		},
		{
			name:            "configure existing release for dogu with pausedReconciliation",
			existingRelease: true,
			doguStopped:     false,
			doguPaused:      true,
			expectedSuspend: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			values := &apiext.JSON{}
			retryInterval := &metav1.Duration{Duration: 30 * time.Second}
			reconcileInterval := &metav1.Duration{Duration: 60 * time.Second}

			var release *fluxhelm.HelmRelease
			var expectedStatus *fluxhelm.HelmReleaseStatus
			if test.existingRelease {
				release = newTestRelease()
				expectedStatus = release.Status.DeepCopy()
			} else {
				release = &fluxhelm.HelmRelease{
					Name:      "dogu-release",
					Namespace: "namespace",
				}
			}
			dogu := newTestDogu(test.doguStopped, test.doguPaused)

			configureHelmRelease(release, dogu, values, retryInterval, reconcileInterval)

			checkExpectedValues(t, release, retryInterval, reconcileInterval, values, test.expectedSuspend)

			if expectedStatus != nil {
				assert.Equal(t, expectedStatus, &release.Status)
			} else {
				assert.Empty(t, release.Status)
			}

			if test.existingRelease {
				// existing label should be retained
				assert.Equal(t, "my.value", release.Labels["my.label"])
			}
		})
	}

	t.Run("mark managed pod templates without changing labels used by Services and NetworkPolicies", func(t *testing.T) {
		release := newTestRelease()
		dogu := newTestDogu(false, false)
		dogu.Spec.Name = "scm"

		configureHelmRelease(release, dogu, nil, nil, &metav1.Duration{})

		require.Len(t, release.Spec.PostRenderers, 1)
		renderer := release.Spec.PostRenderers[0].Kustomize
		require.NotNil(t, renderer)
		var kinds []string
		for _, patch := range renderer.Patches {
			require.NotNil(t, patch.Target)
			kind := patch.Target.Kind
			kinds = append(kinds, kind)
			assert.Equal(t, &kustomize.Selector{Group: "apps", Version: "v1", Kind: kind}, patch.Target)

			var object map[string]any
			require.NoError(t, yaml.UnmarshalStrict([]byte(patch.Patch), &object))
			assert.Equal(t, "apps/v1", object["apiVersion"])
			assert.Equal(t, kind, object["kind"])
			assert.Equal(t, map[string]any{
				"template": map[string]any{"metadata": map[string]any{"annotations": map[string]any{"k8s.cloudogu.com/dogu-pod": "true"}}},
			}, object["spec"])
		}
		assert.ElementsMatch(t, []string{"Deployment", "StatefulSet", "DaemonSet"}, kinds)
	})

	t.Run("propagate schema validation setting and re-enable it", func(t *testing.T) {
		release := &fluxhelm.HelmRelease{}
		dogu := &doguv3.Dogu{}
		values := &apiext.JSON{}
		retryInterval := &metav1.Duration{Duration: 30 * time.Second}
		reconcileInterval := &metav1.Duration{Duration: 60 * time.Second}

		for _, skipValidation := range []bool{false, true, false} {
			dogu.Spec.SkipSchemaValidation = skipValidation

			configureHelmRelease(release, dogu, values, retryInterval, reconcileInterval)

			assert.Equal(t, skipValidation, release.Spec.Install.DisableSchemaValidation, "install")
			assert.Equal(t, skipValidation, release.Spec.Upgrade.DisableSchemaValidation, "upgrade")
		}
	})
}

func newTestDogu(stopped, paused bool) *doguv3.Dogu {
	return &doguv3.Dogu{
		Name:      "dogu",
		Namespace: "namespace",
		Spec: doguv3.DoguSpec{
			Name:                "dogu",
			DoguNamespace:       "namespace",
			Version:             "1.2.3",
			Stopped:             stopped,
			PauseReconciliation: paused,
		},
	}
}

func newTestRelease() *fluxhelm.HelmRelease {
	return &fluxhelm.HelmRelease{
		Name:      "dogu-release",
		Namespace: "namespace",
		Labels: map[string]string{
			"my.label": "my.value",
		},
		Status: fluxhelm.HelmReleaseStatus{
			ObservedGeneration: 1,
			HelmChart:          "oci://helm/chart",
			Failures:           5,
		},
		Spec: fluxhelm.HelmReleaseSpec{
			ChartRef: &fluxhelm.CrossNamespaceSourceReference{
				APIVersion: "v7",
				Kind:       "FunnyKind",
				Name:       "SomeName",
				Namespace:  "other-namespace",
			},
			Interval:    metav1.Duration{Duration: 7 * time.Hour},
			ReleaseName: "some-release",
			DriftDetection: &fluxhelm.DriftDetection{
				Mode: fluxhelm.DriftDetectionDisabled,
				Ignore: []fluxhelm.IgnoreRule{{
					Paths: []string{"path"},
					Target: &kustomize.Selector{
						AnnotationSelector: "app=ces",
					},
				}},
			},
			CommonMetadata: nil,
		},
	}
}

func checkExpectedValues(t *testing.T, release *fluxhelm.HelmRelease, retryInterval *metav1.Duration, reconcileInterval *metav1.Duration, values *apiext.JSON, suspend bool) {
	assert.Equal(t, "dogu-release", release.Name)
	assert.Equal(t, "namespace", release.Namespace)
	assert.Empty(t, release.Spec.ReleaseName)
	assert.Equal(t, "dogu", release.Spec.ChartRef.Name)
	assert.Equal(t, "namespace", release.Spec.ChartRef.Namespace)
	assert.Equal(t, "OCIRepository", release.Spec.ChartRef.Kind)
	assert.Equal(t, "RetryOnFailure", release.Spec.Install.Strategy.Name)
	assert.Equal(t, retryInterval, release.Spec.Install.Strategy.RetryInterval)
	assert.Equal(t, "RetryOnFailure", release.Spec.Upgrade.Strategy.Name)
	assert.Equal(t, retryInterval, release.Spec.Upgrade.Strategy.RetryInterval)
	assert.Equal(t, *reconcileInterval, release.Spec.Interval)
	assert.Equal(t, values, release.Spec.Values)
	assert.Equal(t, fluxhelm.DriftDetectionEnabled, release.Spec.DriftDetection.Mode)
	assert.Empty(t, release.Spec.DriftDetection.Ignore)
	assert.Equal(t, suspend, release.Spec.Suspend)

	assert.Equal(t, "ces", release.Labels["sharding.fluxcd.io/key"])
	assert.Equal(t, "dogu", release.Labels[doguv3.DoguLabelName])
	assert.Equal(t, "1.2.3", release.Labels[doguv3.DoguLabelVersion])

	assert.Equal(t, "ces", release.Spec.CommonMetadata.Labels[resource.LegacyLabelKeyApp])
	assert.Equal(t, "dogu", release.Spec.CommonMetadata.Labels[doguv2.DoguLabelName])

	assert.Equal(t, "dogu", release.Spec.CommonMetadata.Labels[resource.CommonLabelKeyName])
	assert.Equal(t, "1.2.3", release.Spec.CommonMetadata.Labels[resource.CommonLabelKeyVersion])
	assert.Equal(t, "ces", release.Spec.CommonMetadata.Labels[resource.CommonLabelKeyPartOf])
	assert.Equal(t, "ces", release.Spec.CommonMetadata.Labels[resource.CloudoguLabelKeyApp])
}

func TestNewEnsureHelmReleaseStep(t *testing.T) {
	k8sClient := NewMockK8sClient(t)
	operatorConfig := &config.OperatorConfig{
		DoguHelmRetryInterval:          1 * time.Second,
		DoguHelmReconciliationInterval: 2 * time.Minute,
	}
	resolver := newMockValuesResolver(t)
	recorder := NewMockEventRecorder(t)

	step := NewEnsureHelmReleaseStep(k8sClient, operatorConfig, resolver, recorder)

	assert.NotNil(t, step)
	assert.Equal(t, k8sClient, step.k8sClient)
	assert.Equal(t, resolver, step.resolver)
	assert.Equal(t, recorder, step.eventRecorder)
	assert.Equal(t, metav1.Duration{Duration: 1 * time.Second}, step.retryInterval)
	assert.Equal(t, metav1.Duration{Duration: 2 * time.Minute}, step.helmReconcileInterval)
	assert.False(t, step.disableWait)
}

func TestNewEnsureHelmReleaseStep_WithoutWait(t *testing.T) {
	step := NewEnsureHelmReleaseStep(NewMockK8sClient(t), &config.OperatorConfig{}, newMockValuesResolver(t), NewMockEventRecorder(t), WithoutWait())

	assert.True(t, step.disableWait)
}

func TestEnsureHelmReleaseStep_Run_DisableWait(t *testing.T) {
	testScheme := runtime.NewScheme()
	_ = core.AddToScheme(testScheme)
	_ = doguv3.AddToScheme(testScheme)
	_ = fluxhelm.AddToScheme(testScheme)
	doguResource := &doguv3.Dogu{
		Name:      "dogu",
		Namespace: "namespace",
		Spec: doguv3.DoguSpec{
			Name:          "dogu",
			DoguNamespace: "namespace",
			Version:       "1.2.3",
		},
	}

	run := func(t *testing.T, disableWait bool, objects ...client.Object) *fluxhelm.HelmRelease {
		t.Helper()
		k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(objects...).Build()
		resolver := newMockValuesResolver(t)
		resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(values3.Values{}, nil)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, mock.Anything)
		step := &EnsureHelmReleaseStep{k8sClient: k8sClient, resolver: resolver, eventRecorder: recorder, disableWait: disableWait}

		result := step.Run(t.Context(), doguResource)

		require.Equal(t, v3steps.Continue(), result)
		release := &fluxhelm.HelmRelease{}
		require.NoError(t, k8sClient.Get(t.Context(), client.ObjectKey{Namespace: "namespace", Name: "dogu"}, release))

		return release
	}

	t.Run("should disable wait on install and upgrade", func(t *testing.T) {
		release := run(t, true)

		assert.True(t, release.Spec.Install.DisableWait)
		assert.True(t, release.Spec.Upgrade.DisableWait)
	})

	t.Run("should re-enable wait of a release created without wait", func(t *testing.T) {
		existing := &fluxhelm.HelmRelease{
			Name:      "dogu",
			Namespace: "namespace",
			Spec: fluxhelm.HelmReleaseSpec{
				Install: &fluxhelm.Install{DisableWait: true},
				Upgrade: &fluxhelm.Upgrade{DisableWait: true},
			},
		}

		release := run(t, false, existing)

		assert.False(t, release.Spec.Install.DisableWait)
		assert.False(t, release.Spec.Upgrade.DisableWait)
	})
}

func TestEnsureHelmReleaseStep_Run(t *testing.T) {
	testScheme := runtime.NewScheme()
	_ = core.AddToScheme(testScheme)
	_ = doguv3.AddToScheme(testScheme)
	_ = fluxhelm.AddToScheme(testScheme)
	doguResource := &doguv3.Dogu{
		Name:      "dogu",
		Namespace: "namespace",
		Spec: doguv3.DoguSpec{
			Name:          "dogu",
			DoguNamespace: "namespace",
			Version:       "1.2.3",
		},
	}

	tests := []struct {
		name       string
		setupMocks func(*testing.T) (K8sClient, valuesResolver, EventRecorder)
		want       v3steps.StepResult
	}{
		{
			name: "should retry on failing value resolution",
			setupMocks: func(*testing.T) (K8sClient, valuesResolver, EventRecorder) {
				k8sClient := NewMockK8sClient(t)
				resolver := newMockValuesResolver(t)
				resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(nil, assert.AnError)
				return k8sClient, resolver, nil
			},
			want: v3steps.StepResult{
				Err:          fmt.Errorf("failed to prepare HelmRelease values for dogu namespace/dogu: %w", assert.AnError),
				ReadyReason:  "Installing",
				ReadyMessage: "failed to prepare HelmRelease values for dogu namespace/dogu: assert.AnError general error for testing",
				Continue:     false,
			},
		},
		{
			name: "should retry on failing create or patch",
			setupMocks: func(*testing.T) (K8sClient, valuesResolver, EventRecorder) {
				fakeClient := fake.NewClientBuilder().WithScheme(testScheme).Build()
				k8sClient := NewMockK8sClient(t)
				k8sClient.EXPECT().Scheme().Return(testScheme)
				k8sClient.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					return fakeClient.Get(ctx, key, obj)
				})
				k8sClient.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)

				resolver := newMockValuesResolver(t)
				resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(values3.Values{}, nil)
				return k8sClient, resolver, nil
			},
			want: v3steps.StepResult{
				Err:          fmt.Errorf("failed to createOrPatch HelmRelease \"dogu\": %w", assert.AnError),
				ReadyReason:  "Installing",
				ReadyMessage: "failed to createOrPatch HelmRelease \"dogu\": assert.AnError general error for testing",
				Continue:     false,
			},
		},
		{
			name: "should continue on successful creation of helm release",
			setupMocks: func(t *testing.T) (K8sClient, valuesResolver, EventRecorder) {
				k8sClient := fake.NewClientBuilder().WithScheme(testScheme).Build()
				resolver := newMockValuesResolver(t)
				resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(values3.Values{}, nil)
				recorder := NewMockEventRecorder(t)
				recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, "HelmRelease created")
				return k8sClient, resolver, recorder
			},
			want: v3steps.Continue(),
		},
		{
			name: "should continue on successful update of existing helm release",
			setupMocks: func(t *testing.T) (K8sClient, valuesResolver, EventRecorder) {
				release := fluxhelm.HelmRelease{
					Name:      "dogu",
					Namespace: "namespace",
				}
				k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(&release).Build()
				resolver := newMockValuesResolver(t)
				resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(values3.Values{}, nil)
				recorder := NewMockEventRecorder(t)
				recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, "HelmRelease updated")
				return k8sClient, resolver, recorder
			},
			want: v3steps.Continue(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			k8sClient, resolver, recorder := test.setupMocks(t)
			step := &EnsureHelmReleaseStep{k8sClient: k8sClient, resolver: resolver, eventRecorder: recorder}

			result := step.Run(t.Context(), doguResource)

			assert.Equal(t, test.want, result)
		})
	}
}

func TestEnsureHelmReleaseStep_Run_ReleaseModifier(t *testing.T) {
	testScheme := runtime.NewScheme()
	_ = core.AddToScheme(testScheme)
	_ = doguv3.AddToScheme(testScheme)
	_ = fluxhelm.AddToScheme(testScheme)

	run := func(t *testing.T, modifier releaseModifier) (v3steps.StepResult, client.Client) {
		t.Helper()
		doguResource := newTestDogu(false, false)
		k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(doguResource).Build()
		resolver := newMockValuesResolver(t)
		resolver.EXPECT().Resolve(mock.Anything, doguResource).Return(values3.Values{}, nil)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, mock.Anything).Maybe()
		step := NewEnsureHelmReleaseStep(k8sClient, &config.OperatorConfig{}, resolver, recorder, WithReleaseModifier(modifier))

		return step.Run(t.Context(), doguResource), k8sClient
	}

	t.Run("applies the modifier to the HelmRelease it creates", func(t *testing.T) {
		modifier := newMockReleaseModifier(t)
		modifier.EXPECT().Modify(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, _ *doguv3.Dogu, release *fluxhelm.HelmRelease) error {
			release.Spec.Upgrade.Timeout = &metav1.Duration{Duration: time.Minute}
			return nil
		})

		result, k8sClient := run(t, modifier)

		require.Equal(t, v3steps.Continue(), result)
		release := &fluxhelm.HelmRelease{}
		require.NoError(t, k8sClient.Get(t.Context(), client.ObjectKey{Namespace: "namespace", Name: "dogu"}, release))
		assert.Equal(t, &metav1.Duration{Duration: time.Minute}, release.Spec.Upgrade.Timeout)
	})

	t.Run("requeues if the modifier fails", func(t *testing.T) {
		modifier := newMockReleaseModifier(t)
		modifier.EXPECT().Modify(mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)

		result, _ := run(t, modifier)

		require.ErrorIs(t, result.Err, assert.AnError)
		assert.Equal(t, doguv3.ReasonInstalling, result.ReadyReason)
	})
}
