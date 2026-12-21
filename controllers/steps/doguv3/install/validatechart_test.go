package install

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/charts"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/pvc"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// The consumer-side interfaces must stay satisfied by the real production types.
var (
	_ chartService   = (*charts.Service)(nil)
	_ valuesResolver = (*values.Resolver)(nil)
	_ ResizeChecker  = pvc.NewResizeChecker(nil)
)

var resolvedValues = values.Values{"replicaCount": 1}

func newValidationFakeClient(doguResource *v3beta1.Dogu) K8sClient {
	return fake.NewClientBuilder().
		WithScheme(testScheme).
		WithObjects(doguResource).
		WithStatusSubresource(&v3beta1.Dogu{}).
		Build()
}

func TestValidateChartStep_Run(t *testing.T) {
	tests := []struct {
		name      string
		skip      bool
		wantCheck bool
		setup     func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu)
		want      doguv3.StepResult
		assertFn  func(t *testing.T, doguResource *v3beta1.Dogu)
	}{
		{
			name:      "continue when schema is valid and the chart renders",
			wantCheck: true,
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				cs := newMockChartService(t)
				cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
				cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, nil)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Continue(),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionTrue, v3beta1.ReasonValid)
				assertCondition(t, doguResource, v3beta1.ConditionSchemaValidationSkipped, metav1.ConditionFalse, v3beta1.ReasonSchemaValidationEnabled)
			},
		},
		{
			name: "abort when the values violate the schema and do not render",
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				cs := newMockChartService(t)
				cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(assert.AnError)
				// Render must not be called once the schema check fails.
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Abort(v3beta1.ReasonInstallFailed, "values do not satisfy the chart schema: "+assert.AnError.Error()),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionFalse, v3beta1.ReasonSchemaInvalid)
				assertCondition(t, doguResource, v3beta1.ConditionSchemaValidationSkipped, metav1.ConditionFalse, v3beta1.ReasonSchemaValidationEnabled)
			},
		},
		{
			name:      "skip schema validation and continue when the chart renders",
			skip:      true,
			wantCheck: true,
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				doguResource.Spec.SkipSchemaValidation = true
				cs := newMockChartService(t)
				// ValidateValues must not be called when schema validation is skipped.
				cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, nil)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Continue(),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionTrue, v3beta1.ReasonValid)
				assertCondition(t, doguResource, v3beta1.ConditionSchemaValidationSkipped, metav1.ConditionTrue, v3beta1.ReasonSchemaValidationDisabled)
			},
		},
		{
			name: "abort with render failure even when schema validation is skipped",
			skip: true,
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				doguResource.Spec.SkipSchemaValidation = true
				cs := newMockChartService(t)
				cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, assert.AnError)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Abort(v3beta1.ReasonInstallFailed, "chart could not be rendered: "+assert.AnError.Error()),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionFalse, v3beta1.ReasonRenderFailed)
				assertCondition(t, doguResource, v3beta1.ConditionSchemaValidationSkipped, metav1.ConditionTrue, v3beta1.ReasonSchemaValidationDisabled)
			},
		},
		{
			name: "abort with render failure after a valid schema",
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				cs := newMockChartService(t)
				cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
				cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, assert.AnError)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Abort(v3beta1.ReasonInstallFailed, "chart could not be rendered: "+assert.AnError.Error()),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionFalse, v3beta1.ReasonRenderFailed)
			},
		},
		{
			name: "reject a conflicting dogu pod annotation before rollout",
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				rendered := toUnstructured(t, &appsv1.StatefulSet{
					APIVersion: "apps/v1", Kind: "StatefulSet", Name: "conflicting-workload",
					Spec: appsv1.StatefulSetSpec{
						Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nexus"}},
						Template: corev1.PodTemplateSpec{
							Labels:      map[string]string{"app": "nexus"},
							Annotations: map[string]string{"k8s.cloudogu.com/dogu-pod": "false"},
						},
					},
				})
				cs := newMockChartService(t)
				cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
				cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(rendered, nil)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.Abort(v3beta1.ReasonInstallFailed,
				`StatefulSet "conflicting-workload": pod annotation k8s.cloudogu.com/dogu-pod="false" conflicts with the operator's value "true"`),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assertCondition(t, doguResource, v3beta1.ConditionValid, metav1.ConditionFalse, v3beta1.ReasonRenderFailed)
			},
		},
		{
			name: "requeue when the values cannot be resolved",
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				cs := newMockChartService(t)
				rs := newMockValuesResolver(t)
				rs.EXPECT().Resolve(mock.Anything, doguResource).Return(nil, assert.AnError)
				return cs, rs, newValidationFakeClient(doguResource), doguResource
			},
			want: doguv3.RequeueWithError(fmt.Errorf("failed to resolve values for dogu %s/%s: %w", testDoguResource.Namespace, testDoguResource.Name,
				assert.AnError), v3beta1.ReasonInstalling),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assert.Nil(t, apimeta.FindStatusCondition(doguResource.Status.Conditions, v3beta1.ConditionValid))
			},
		},
		{
			name: "continue without checking if PauseReconciliation is set",
			setup: func(t *testing.T) (*mockChartService, *mockValuesResolver, K8sClient, *v3beta1.Dogu) {
				doguResource := testDoguResource.DeepCopy()
				doguResource.Spec.PauseReconciliation = true
				return nil, nil, nil, doguResource
			},
			want: doguv3.Continue(),
			assertFn: func(t *testing.T, doguResource *v3beta1.Dogu) {
				assert.Nil(t, apimeta.FindStatusCondition(doguResource.Status.Conditions, v3beta1.ConditionValid))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs, rs, k8sClient, doguResource := tt.setup(t)
			rc := NewMockResizeChecker(t)
			if tt.wantCheck {
				rc.EXPECT().Check(mock.Anything, testNamespace, []*unstructured.Unstructured(nil)).Return(pvc.CheckResult{}, nil)
			}
			step := NewValidateChartStep(cs, rs, rc, k8sClient)

			got := step.Run(testCtx, doguResource)

			assert.Equal(t, tt.want, got)
			tt.assertFn(t, doguResource)
		})
	}
}

func TestValidateChartStep_Run_protectsServiceSelectorOnUpgrade(t *testing.T) {
	dogu := testDoguResource.DeepCopy()
	dogu.Status.InstalledVersion = "0.9.0"
	rendered := toUnstructured(t,
		&appsv1.Deployment{
			APIVersion: "apps/v1", Kind: "Deployment", Name: "server",
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nexus"}},
				Template: corev1.PodTemplateSpec{Labels: map[string]string{"app": "nexus", "dogu.name": "nexus-server"}},
			},
		},
		&appsv1.Deployment{
			APIVersion: "apps/v1", Kind: "Deployment", Name: "worker",
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
					{Key: "dogu.name", Operator: metav1.LabelSelectorOpDoesNotExist},
				}},
				Template: corev1.PodTemplateSpec{Labels: map[string]string{"app": "worker"}},
			},
		},
		&corev1.Service{
			APIVersion: "v1", Kind: "Service", Name: "server",
			Spec: corev1.ServiceSpec{Selector: map[string]string{"dogu.name": "nexus-server"}},
		},
	)
	var original []*unstructured.Unstructured
	for _, resource := range rendered {
		original = append(original, resource.DeepCopy())
	}

	cs := newMockChartService(t)
	cs.EXPECT().ValidateValues(mock.Anything, dogu, map[string]any(resolvedValues)).Return(nil)
	cs.EXPECT().Render(mock.Anything, dogu, map[string]any(resolvedValues)).Return(rendered, nil)
	rs := newMockValuesResolver(t)
	rs.EXPECT().Resolve(mock.Anything, dogu).Return(resolvedValues, nil)
	cl := newValidationFakeClient(dogu)
	step := NewValidateChartStep(cs, rs, pvc.NewResizeChecker(cl), cl)

	result := step.Run(t.Context(), dogu)

	assert.Equal(t, doguv3.Continue(), result)
	assertCondition(t, dogu, v3beta1.ConditionValid, metav1.ConditionTrue, v3beta1.ReasonValid)
	assert.Equal(t, original, rendered, "validation must preserve pod labels and workload and Service selectors")
}

func TestValidateChartStep_Run_requeuesWhenStatusUpdateFails(t *testing.T) {
	doguResource := testDoguResource.DeepCopy()
	cs := newMockChartService(t)
	cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
	cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, nil)
	rs := newMockValuesResolver(t)
	rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)

	k8sClient := fake.NewClientBuilder().
		WithScheme(testScheme).
		WithObjects(doguResource).
		WithStatusSubresource(&v3beta1.Dogu{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourceUpdate: func(_ context.Context, _ client.Client, _ string, _ client.Object, _ ...client.SubResourceUpdateOption) error {
				return conflictErr
			},
		}).
		Build()
	rc := NewMockResizeChecker(t)
	rc.EXPECT().Check(mock.Anything, testNamespace, []*unstructured.Unstructured(nil)).Return(pvc.CheckResult{}, nil)

	step := NewValidateChartStep(cs, rs, rc, k8sClient)

	got := step.Run(testCtx, doguResource)

	require.Error(t, got.Err)
	assert.ErrorContains(t, got.Err, "failed to update dogu validation conditions")
	assert.Equal(t, v3beta1.ReasonInstalling, got.ReadyReason)
	assert.False(t, got.Continue)
}

func TestValidateChartStep_Run_volumeCheck(t *testing.T) {
	shrinkErr := &pvc.VolumeShrinkError{PVC: client.ObjectKey{Namespace: testNamespace, Name: "data"}, Current: resource.MustParse("2Gi"), Desired: resource.MustParse("1Gi")}
	storageClassErr := &pvc.StorageClassImmutableError{PVC: client.ObjectKey{Namespace: testNamespace, Name: "data"}, Current: ptr.To("standard"), Desired: ptr.To("fast")}

	tests := []struct {
		name      string
		checkErr  error
		want      doguv3.StepResult
		wantValid metav1.ConditionStatus
		reason    string
	}{
		{
			name:      "continue when no volume is shrunk or changes its storage class",
			want:      doguv3.Continue(),
			wantValid: metav1.ConditionTrue,
			reason:    v3beta1.ReasonValid,
		},
		{
			name:      "abort when a volume would shrink",
			checkErr:  shrinkErr,
			want:      doguv3.Abort(v3beta1.ReasonInstallFailed, `volumes cannot be changed as requested: cannot shrink PVC "ecosystem/data" from 2Gi to 1Gi`),
			wantValid: metav1.ConditionFalse,
			reason:    v3beta1.ReasonVolumeShrink,
		},
		{
			name:      "abort when a volume would change its storage class",
			checkErr:  storageClassErr,
			want:      doguv3.Abort(v3beta1.ReasonInstallFailed, `volumes cannot be changed as requested: cannot change storage class of PVC "ecosystem/data" from "standard" to "fast"`),
			wantValid: metav1.ConditionFalse,
			reason:    v3beta1.ReasonStorageClassImmutable,
		},
		{
			name:      "abort with shrink when additionally another volume is not ready",
			checkErr:  errors.Join(assert.AnError, shrinkErr),
			want:      doguv3.Abort(v3beta1.ReasonInstallFailed, "volumes cannot be changed as requested: "+errors.Join(assert.AnError, shrinkErr).Error()),
			wantValid: metav1.ConditionFalse,
			reason:    v3beta1.ReasonVolumeShrink,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doguResource := testDoguResource.DeepCopy()
			rendered := renderedChart(t)
			cs := newMockChartService(t)
			cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
			cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(rendered, nil)
			rs := newMockValuesResolver(t)
			rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
			rc := NewMockResizeChecker(t)
			rc.EXPECT().Check(mock.Anything, testNamespace, rendered).Return(pvc.CheckResult{}, tt.checkErr)
			step := NewValidateChartStep(cs, rs, rc, newValidationFakeClient(doguResource))

			got := step.Run(testCtx, doguResource)

			assert.Equal(t, tt.want, got)
			assertCondition(t, doguResource, v3beta1.ConditionValid, tt.wantValid, tt.reason)
		})
	}
}

func TestValidateChartStep_Run_requeuesWhenVolumeCheckFails(t *testing.T) {
	doguResource := testDoguResource.DeepCopy()
	cs := newMockChartService(t)
	cs.EXPECT().ValidateValues(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil)
	cs.EXPECT().Render(mock.Anything, doguResource, map[string]any(resolvedValues)).Return(nil, nil)
	rs := newMockValuesResolver(t)
	rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)
	rc := NewMockResizeChecker(t)
	rc.EXPECT().Check(mock.Anything, testNamespace, []*unstructured.Unstructured(nil)).Return(pvc.CheckResult{}, assert.AnError)
	step := NewValidateChartStep(cs, rs, rc, newValidationFakeClient(doguResource))

	got := step.Run(testCtx, doguResource)

	assert.Equal(t, doguv3.RequeueWithError(fmt.Errorf("failed to check volumes: %w", assert.AnError), v3beta1.ReasonInstalling), got)
	assert.Nil(t, apimeta.FindStatusCondition(doguResource.Status.Conditions, v3beta1.ConditionValid))
}

func TestValidateChartStep_Run_skipsStatusUpdateWhenConditionsAreUnchanged(t *testing.T) {
	tests := []struct {
		name          string
		validateErr   error
		validStatus   metav1.ConditionStatus
		validReason   string
		validMessage  string
		want          doguv3.StepResult
		wantUpdates   int
		existingValid bool
	}{
		{
			name:          "valid chart with persisted conditions",
			validStatus:   metav1.ConditionTrue,
			validReason:   v3beta1.ReasonValid,
			validMessage:  "chart values satisfy the schema, the chart renders successfully and no volume shrinks or changes its storage class",
			want:          doguv3.Continue(),
			existingValid: true,
		},
		{
			name:          "invalid chart with persisted conditions",
			validateErr:   assert.AnError,
			validStatus:   metav1.ConditionFalse,
			validReason:   v3beta1.ReasonSchemaInvalid,
			validMessage:  "values do not satisfy the chart schema: " + assert.AnError.Error(),
			want:          doguv3.Abort(v3beta1.ReasonInstallFailed, "values do not satisfy the chart schema: "+assert.AnError.Error()),
			existingValid: true,
		},
		{
			name:        "valid chart without persisted conditions",
			want:        doguv3.Continue(),
			wantUpdates: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doguResource := testDoguResource.DeepCopy()
			if tt.existingValid {
				apimeta.SetStatusCondition(&doguResource.Status.Conditions, metav1.Condition{
					Type: v3beta1.ConditionSchemaValidationSkipped, Status: metav1.ConditionFalse,
					Reason: v3beta1.ReasonSchemaValidationEnabled, Message: "schema validation is enabled", ObservedGeneration: doguResource.Generation,
				})
				apimeta.SetStatusCondition(&doguResource.Status.Conditions, metav1.Condition{
					Type: v3beta1.ConditionValid, Status: tt.validStatus,
					Reason: tt.validReason, Message: tt.validMessage, ObservedGeneration: doguResource.Generation,
				})
			}
			cs := newMockChartService(t)
			cs.EXPECT().ValidateValues(mock.Anything, doguResource, resolvedValues).Return(tt.validateErr)
			rc := NewMockResizeChecker(t)
			if tt.validateErr == nil {
				cs.EXPECT().Render(mock.Anything, doguResource, resolvedValues).Return(nil, nil)
				rc.EXPECT().Check(mock.Anything, testNamespace, []*unstructured.Unstructured(nil)).Return(pvc.CheckResult{}, nil)
			}
			rs := newMockValuesResolver(t)
			rs.EXPECT().Resolve(mock.Anything, doguResource).Return(resolvedValues, nil)

			updates := 0
			k8sClient := fake.NewClientBuilder().
				WithScheme(testScheme).
				WithObjects(doguResource).
				WithStatusSubresource(&v3beta1.Dogu{}).
				WithInterceptorFuncs(interceptor.Funcs{
					SubResourceUpdate: func(ctx context.Context, c client.Client, subResourceName string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
						updates++
						return c.SubResource(subResourceName).Update(ctx, obj, opts...)
					},
				}).
				Build()

			got := NewValidateChartStep(cs, rs, rc, k8sClient).Run(testCtx, doguResource)

			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantUpdates, updates)
		})
	}
}

func assertCondition(t *testing.T, doguResource *v3beta1.Dogu, condType string, status metav1.ConditionStatus, reason string) {
	t.Helper()
	cond := apimeta.FindStatusCondition(doguResource.Status.Conditions, condType)
	require.NotNil(t, cond, "condition %q must be set", condType)
	assert.Equal(t, status, cond.Status, "condition %q status", condType)
	assert.Equal(t, reason, cond.Reason, "condition %q reason", condType)
}
