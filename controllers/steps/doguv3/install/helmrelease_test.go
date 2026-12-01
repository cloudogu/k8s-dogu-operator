package install

import (
	"context"
	"encoding/json"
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
)

func Test_combineValues(t *testing.T) {
	t.Run("should combine values from without error", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		assembledDoguValues := values3.Values{"foo": "bar", "fqdn": "example.invalid", "logging": "error"}
		valueAsmMock := newMockValueAssembler(t)
		var doguMetadataValues []byte
		doguValuesMetadataSvcMock := newMockChartService(t)
		doguValuesMetadataSvcMock.EXPECT().DoguMetaValues(testCtx, inputDogu).Return(doguMetadataValues, true, nil)
		doguValuesMetadataSvcMock.EXPECT().RuntimePatchTemplate(testCtx, inputDogu).Return(nil, false, nil)
		valueAsmMock.EXPECT().Assemble(testCtx, inputDogu, doguMetadataValues, []byte(nil)).Return(assembledDoguValues, nil)

		// when
		actual, err := combineValues(testCtx, inputDogu, doguValuesMetadataSvcMock, valueAsmMock)

		// then
		require.NoError(t, err)
		expectedVal := values3.Values{"foo": "bar", "fqdn": "example.invalid", "logging": "error"}
		expectedBytes, err := json.Marshal(expectedVal)
		expectedJson := apiext.JSON{Raw: expectedBytes}
		assert.Equal(t, expectedJson, *actual)
	})

	t.Run("should fail on dogu metadata value service retrieval", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		valueAsmMock := newMockValueAssembler(t)
		doguValuesMetadataSvcMock := newMockChartService(t)
		doguValuesMetadataSvcMock.EXPECT().DoguMetaValues(testCtx, inputDogu).Return(nil, false, assert.AnError)

		// when
		_, err := combineValues(testCtx, inputDogu, doguValuesMetadataSvcMock, valueAsmMock)

		// then
		require.Error(t, err)
		assert.ErrorContains(t, err, "failed to retrieve dogu metadata values: ")
	})

	t.Run("should fail on dogu value assembly", func(t *testing.T) {
		// given
		inputDogu := &doguv3.Dogu{}
		var doguMetadataValues []byte
		doguValuesMetadataSvcMock := newMockChartService(t)
		doguValuesMetadataSvcMock.EXPECT().DoguMetaValues(testCtx, inputDogu).Return(doguMetadataValues, true, nil)
		doguValuesMetadataSvcMock.EXPECT().RuntimePatchTemplate(testCtx, inputDogu).Return(nil, false, nil)
		valueAsmMock := newMockValueAssembler(t)
		valueAsmMock.EXPECT().Assemble(testCtx, inputDogu, doguMetadataValues, []byte(nil)).Return(nil, assert.AnError)

		// when
		_, err := combineValues(testCtx, inputDogu, doguValuesMetadataSvcMock, valueAsmMock)

		// then
		require.Error(t, err)
		assert.ErrorContains(t, err, "failed to assemble dogu values: ")
	})
}

func TestCombineValues_PatchRetrieval(t *testing.T) {
	for _, tt := range []struct {
		name          string
		found         bool
		source        []byte
		retrievalErr  error
		errorContains string
	}{
		{name: "absent file is optional"},
		{name: "present nil file fails", found: true, errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present empty file fails", found: true, source: []byte{}, errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present whitespace file fails", found: true, source: []byte("\t\n    "), errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present YAML remains present", found: true, source: []byte("---\nkey: value")},
		{name: "retrieval error stops assembly", retrievalErr: assert.AnError, errorContains: "failed to retrieve runtime patch template"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dogu := &doguv3.Dogu{}
			service := newMockChartService(t)
			service.EXPECT().DoguMetaValues(testCtx, dogu).Return(nil, false, nil).Once()
			service.EXPECT().RuntimePatchTemplate(testCtx, dogu).Return(tt.source, tt.found, tt.retrievalErr).Once()
			assembler := newMockValueAssembler(t)
			if tt.errorContains == "" {
				assembler.EXPECT().Assemble(testCtx, dogu, []byte(nil), tt.source).Return(values3.Values{}, nil).Once()
			}

			got, err := combineValues(testCtx, dogu, service, assembler)

			if tt.errorContains != "" {
				require.ErrorContains(t, err, tt.errorContains)
				if tt.retrievalErr != nil {
					assert.ErrorIs(t, err, tt.retrievalErr)
				}
				assert.Nil(t, got)
			} else {
				require.NoError(t, err)
				assert.Equal(t, `{}`, string(got.Raw))
			}
		})
	}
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
	valueService := newMockChartService(t)
	assembler := newMockValueAssembler(t)
	recorder := NewMockEventRecorder(t)

	step := NewEnsureHelmReleaseStep(k8sClient, operatorConfig, valueService, assembler, recorder)

	assert.NotNil(t, step)
	assert.Equal(t, k8sClient, step.k8sClient)
	assert.Equal(t, valueService, step.chartService)
	assert.Equal(t, recorder, step.eventRecorder)
	assert.Equal(t, metav1.Duration{Duration: 1 * time.Second}, step.retryInterval)
	assert.Equal(t, metav1.Duration{Duration: 2 * time.Minute}, step.helmReconcileInterval)
	assert.False(t, step.disableWait)
}

func TestNewEnsureHelmReleaseStep_WithoutWait(t *testing.T) {
	step := NewEnsureHelmReleaseStep(NewMockK8sClient(t), &config.OperatorConfig{}, newMockChartService(t), newMockValueAssembler(t), NewMockEventRecorder(t), WithoutWait())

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
	globalConfig := core.ConfigMap{
		Namespace: "namespace",
		Name:      "global-config",
		Data: map[string]string{
			"config.yaml": "{}",
		},
	}

	run := func(t *testing.T, disableWait bool, objects ...client.Object) *fluxhelm.HelmRelease {
		t.Helper()
		k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(append(objects, &globalConfig)...).Build()
		service := newMockChartService(t)
		service.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, nil)
		service.EXPECT().RuntimePatchTemplate(mock.Anything, doguResource).Return(nil, false, nil)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, mock.Anything)
		step := &EnsureHelmReleaseStep{k8sClient: k8sClient, chartService: service, eventRecorder: recorder, assembler: values3.NewAssembler(k8sClient), disableWait: disableWait}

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
	globalConfig := core.ConfigMap{
		Namespace: "namespace",
		Name:      "global-config",
		Data: map[string]string{
			"config.yaml": "{}",
		},
	}

	tests := []struct {
		name       string
		setupMocks func(*testing.T) (K8sClient, chartService, EventRecorder)
		want       v3steps.StepResult
	}{
		{
			name: "should retry on failing value assembling",
			setupMocks: func(*testing.T) (K8sClient, chartService, EventRecorder) {
				k8sClient := NewMockK8sClient(t)
				metaValueService := newMockChartService(t)
				metaValueService.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, assert.AnError)
				return k8sClient, metaValueService, nil
			},
			want: v3steps.StepResult{
				Err:          fmt.Errorf("failed to prepare HelmRelease values for dogu namespace/dogu: %w", fmt.Errorf("failed to retrieve dogu metadata values: %w", assert.AnError)),
				ReadyReason:  "Installing",
				ReadyMessage: "failed to prepare HelmRelease values for dogu namespace/dogu: failed to retrieve dogu metadata values: assert.AnError general error for testing",
				Continue:     false,
			},
		},
		{
			name: "should retry on failing create or patch",
			setupMocks: func(*testing.T) (K8sClient, chartService, EventRecorder) {
				fakeClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(&globalConfig).Build()
				k8sClient := NewMockK8sClient(t)
				k8sClient.EXPECT().Scheme().Return(testScheme)
				k8sClient.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					return fakeClient.Get(ctx, key, obj)
				})
				k8sClient.EXPECT().Create(mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)

				service := newMockChartService(t)
				service.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, nil)
				service.EXPECT().RuntimePatchTemplate(mock.Anything, doguResource).Return(nil, false, nil)
				return k8sClient, service, nil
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
			setupMocks: func(t *testing.T) (K8sClient, chartService, EventRecorder) {
				k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(&globalConfig).Build()
				service := newMockChartService(t)
				service.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, nil)
				service.EXPECT().RuntimePatchTemplate(mock.Anything, doguResource).Return(nil, false, nil)
				recorder := NewMockEventRecorder(t)
				recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, "HelmRelease created")
				return k8sClient, service, recorder
			},
			want: v3steps.Continue(),
		},
		{
			name: "should continue on successful update of existing helm release",
			setupMocks: func(t *testing.T) (K8sClient, chartService, EventRecorder) {
				release := fluxhelm.HelmRelease{
					Name:      "dogu",
					Namespace: "namespace",
				}
				k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(&globalConfig, &release).Build()
				service := newMockChartService(t)
				service.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, nil)
				service.EXPECT().RuntimePatchTemplate(mock.Anything, doguResource).Return(nil, false, nil)
				recorder := NewMockEventRecorder(t)
				recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, "HelmRelease updated")
				return k8sClient, service, recorder
			},
			want: v3steps.Continue(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			k8sClient, metaValueService, recorder := test.setupMocks(t)
			step := &EnsureHelmReleaseStep{k8sClient: k8sClient, chartService: metaValueService, eventRecorder: recorder, assembler: values3.NewAssembler(k8sClient)}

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
		globalConfig := &core.ConfigMap{Namespace: "namespace", Name: "global-config", Data: map[string]string{"config.yaml": "{}"}}
		k8sClient := fake.NewClientBuilder().WithScheme(testScheme).WithObjects(doguResource, globalConfig).Build()
		service := newMockChartService(t)
		service.EXPECT().DoguMetaValues(mock.Anything, doguResource).Return(nil, false, nil)
		service.EXPECT().RuntimePatchTemplate(mock.Anything, doguResource).Return(nil, false, nil)
		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(doguResource, core.EventTypeNormal, doguv3.ConditionChartAvailable, mock.Anything).Maybe()
		step := NewEnsureHelmReleaseStep(k8sClient, &config.OperatorConfig{}, service, values3.NewAssembler(k8sClient), recorder, WithReleaseModifier(modifier))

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
