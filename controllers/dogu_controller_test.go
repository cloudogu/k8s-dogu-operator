package controllers

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	v2 "github.com/cloudogu/k8s-dogu-lib/v3/api/v2"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	opConfig "github.com/cloudogu/k8s-dogu-operator/v3/controllers/config"
	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	v3 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	controllerruntime "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

func TestNewDoguReconciler(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		// given
		oldWebhookFn := webhookRegister
		webhookRegister = func(mgr ctrlManager) error {
			return nil
		}
		defer func() {
			webhookRegister = oldWebhookFn
		}()

		managerMock := newMockCtrlManager(t)
		managerMock.EXPECT().GetControllerOptions().Return(config.Controller{})
		managerMock.EXPECT().GetScheme().Return(getTestScheme())
		managerMock.EXPECT().GetLogger().Return(logr.Logger{})
		managerMock.EXPECT().Add(mock.Anything).Return(nil)
		managerMock.EXPECT().GetCache().Return(nil)
		managerMock.EXPECT().GetRESTMapper().Return(nil)

		// when
		reconciler, err := NewDoguReconciler(nil, nil, nil, nil, nil, nil, nil, nil, nil, managerMock, &opConfig.OperatorConfig{ExpositionEnabled: true, WarpMenuEntryEnabled: true})

		// then
		assert.NoError(t, err)
		assert.NotNil(t, reconciler)
		assert.True(t, reconciler.expositionEnabled)
		assert.True(t, reconciler.warpMenuEntryEnabled)
	})

	t.Run("should return error on error registering the webhook", func(t *testing.T) {
		// given
		oldWebhookFn := webhookRegister
		webhookRegister = func(mgr ctrlManager) error {
			return assert.AnError
		}
		defer func() {
			webhookRegister = oldWebhookFn
		}()

		// when
		_, err := NewDoguReconciler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, &opConfig.OperatorConfig{ExpositionEnabled: true, WarpMenuEntryEnabled: true})

		// then
		require.Error(t, err)
	})
}

func TestDoguReconciler_Reconcile(t *testing.T) {
	testRequest := controllerruntime.Request{NamespacedName: types.NamespacedName{Name: testCasDoguName, Namespace: testNamespace}}
	testTimestamp := new(v1.NewTime(time.Now()))
	type fields struct {
		clientFn              func(t *testing.T) client.Client
		doguChangeHandlerFn   func(t *testing.T) DoguUsecase
		doguDeleteHandlerFn   func(t *testing.T) DoguUsecase
		doguV3ChangeHandlerFn func(t *testing.T) DoguV3InstallOrChangeUseCase
		doguV3DeleteHandlerFn func(t *testing.T) DoguV3DeleteUseCase
		doguInterfaceFn       func(t *testing.T) doguInterface
		requeueHandlerV2Fn    func(t *testing.T) RequeueHandlerV2
		eventRecorderFn       func(t *testing.T) eventRecorder
		doguV3Enabled         bool
	}
	tests := []struct {
		name    string
		fields  fields
		req     controllerruntime.Request
		want    controllerruntime.Result
		wantErr assert.ErrorAssertionFunc
	}{
		{
			name: "should fail to get dogu resource",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					mck := NewMockK8sClient(t)
					mck.EXPECT().Get(testCtx, types.NamespacedName{}, &v2.Dogu{}).Return(assert.AnError)
					return mck
				},
				requeueHandlerV2Fn: func(t *testing.T) RequeueHandlerV2 {
					mck := NewMockRequeueHandlerV2(t)
					mck.EXPECT().Handle(testCtx, &v2.Dogu{}, assert.AnError, time.Duration(0)).Return(controllerruntime.Result{RequeueAfter: requeueTime}, nil)
					return mck
				},
			},
			req:     controllerruntime.Request{},
			want:    controllerruntime.Result{RequeueAfter: requeueTime},
			wantErr: assert.NoError,
		},
		{
			name: "should not reconcile dogu api version v3 if not enabled",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					mck := NewMockK8sClient(t)
					dogu := &v2.Dogu{}
					mck.EXPECT().Get(testCtx, types.NamespacedName{Name: testCasDoguName, Namespace: testNamespace}, dogu).Return(nil).Run(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) {
						*obj.(*v2.Dogu) = v2.Dogu{
							Name: testCasDoguName, Namespace: testNamespace, Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": "v3"},
							Spec: v2.DoguSpec{Name: "official/" + testCasDoguName},
						}
					})
					return mck
				},
			},
			req:     testRequest,
			want:    controllerruntime.Result{},
			wantErr: assert.NoError,
		},
		{
			name: "should reconcile new change dogu api version v3",
			fields: fields{
				doguV3Enabled: true,
				clientFn: func(t *testing.T) client.Client {
					mck := NewMockK8sClient(t)
					dogu := &v2.Dogu{}
					mck.EXPECT().Get(testCtx, types.NamespacedName{Name: testCasDoguName, Namespace: testNamespace}, dogu).Return(nil).Run(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) {
						*obj.(*v2.Dogu) = v2.Dogu{
							ObjectMeta: v1.ObjectMeta{Name: testCasDoguName, Namespace: testNamespace, Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": "v3"}},
							Spec:       v2.DoguSpec{Name: "official/" + testCasDoguName},
						}
					})
					return mck
				},
				doguV3ChangeHandlerFn: func(t *testing.T) DoguV3InstallOrChangeUseCase {
					v3HandlerMock := NewMockDoguV3InstallOrChangeUseCase(t)
					v3Dogu := &v3beta1.Dogu{
						ObjectMeta: v1.ObjectMeta{Name: testCasDoguName, Namespace: testNamespace, Annotations: map[string]string{}},
						Spec: v3beta1.DoguSpec{
							DoguApiVersion: "v3",
							Name:           testCasDoguName,
							DoguNamespace:  "official",
						},
					}
					v3HandlerMock.EXPECT().HandleUntilApplied(testCtx, v3Dogu).Return(0, nil)
					return v3HandlerMock
				},
			},
			req:     testRequest,
			want:    controllerruntime.Result{},
			wantErr: assert.NoError,
		},
		{
			name: "should reconcile new delete dogu api version v3",
			fields: fields{
				doguV3Enabled: true,
				clientFn: func(t *testing.T) client.Client {
					mck := NewMockK8sClient(t)
					dogu := &v2.Dogu{}
					mck.EXPECT().Get(testCtx, types.NamespacedName{Name: testCasDoguName, Namespace: testNamespace}, dogu).Return(nil).Run(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) {
						*obj.(*v2.Dogu) = v2.Dogu{
							ObjectMeta: v1.ObjectMeta{Name: testCasDoguName, Namespace: testNamespace, DeletionTimestamp: testTimestamp, Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": "v3"}},
							Spec:       v2.DoguSpec{Name: "official/" + testCasDoguName},
						}
					})
					return mck
				},
				doguV3DeleteHandlerFn: func(t *testing.T) DoguV3DeleteUseCase {
					v3HandlerMock := NewMockDoguV3DeleteUseCase(t)
					v3Dogu := &v3beta1.Dogu{
						ObjectMeta: v1.ObjectMeta{Name: testCasDoguName, Namespace: testNamespace, DeletionTimestamp: testTimestamp, Annotations: map[string]string{}},
						Spec: v3beta1.DoguSpec{
							DoguApiVersion: "v3",
							Name:           testCasDoguName,
							DoguNamespace:  "official",
						},
					}
					v3HandlerMock.EXPECT().HandleUntilApplied(testCtx, v3Dogu).Return(0, nil)
					return v3HandlerMock
				},
			},
			req:     testRequest,
			want:    controllerruntime.Result{},
			wantErr: assert.NoError,
		},
		{
			name: "should stop reconciliation on invalid dogu v2 to v3 conversion",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					mck := NewMockK8sClient(t)
					dogu := &v2.Dogu{}
					mck.EXPECT().Get(testCtx, types.NamespacedName{Name: testCasDoguName, Namespace: testNamespace}, dogu).Return(nil).Run(func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) {
						*obj.(*v2.Dogu) = v2.Dogu{
							ObjectMeta: v1.ObjectMeta{Name: testCasDoguName, Namespace: testNamespace, Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": "v4"}},
						}
					})
					return mck
				},
			},
			req:     testRequest,
			want:    controllerruntime.Result{},
			wantErr: assert.NoError,
		},
		{
			name: "should stop if dogu resource not found",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					scheme := runtime.NewScheme()
					err := v2.AddToScheme(scheme)
					require.NoError(t, err)
					mck := fake.NewClientBuilder().
						WithScheme(scheme).
						Build()

					return mck
				},
			},
			req:     controllerruntime.Request{},
			want:    controllerruntime.Result{},
			wantErr: assert.NoError,
		},
		{
			name: "should fail to update dogu resource",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					scheme := runtime.NewScheme()
					err := v2.AddToScheme(scheme)
					require.NoError(t, err)
					doguResource := &v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}
					mck := fake.NewClientBuilder().
						WithScheme(scheme).
						WithObjects(doguResource).
						Build()

					return mck
				},
				doguChangeHandlerFn: func(t *testing.T) DoguUsecase {
					mck := NewMockDoguUsecase(t)
					mck.EXPECT().HandleUntilApplied(testCtx, mock.Anything).Return(0, false, nil)
					return mck
				},
				doguDeleteHandlerFn: func(t *testing.T) DoguUsecase {
					return NewMockDoguUsecase(t)
				},
				doguInterfaceFn: func(t *testing.T) doguInterface {
					mck := newMockDoguInterface(t)
					mck.EXPECT().UpdateStatusWithRetry(testCtx, mock.Anything, mock.Anything, v1.UpdateOptions{}).Return(nil, assert.AnError)
					return mck
				},
				eventRecorderFn: func(t *testing.T) eventRecorder {
					mck := newMockEventRecorder(t)
					mck.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")
					return mck
				},
				requeueHandlerV2Fn: func(t *testing.T) RequeueHandlerV2 {
					mck := NewMockRequeueHandlerV2(t)
					mck.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), errors.Join(assert.AnError), time.Duration(0)).Return(controllerruntime.Result{RequeueAfter: requeueTime}, nil)
					return mck
				},
			},
			req:     controllerruntime.Request{NamespacedName: types.NamespacedName{Name: testDoguName}},
			want:    controllerruntime.Result{RequeueAfter: requeueTime},
			wantErr: assert.NoError,
		},
		{
			name: "should succeed to update dogu resource on error",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					scheme := runtime.NewScheme()
					err := v2.AddToScheme(scheme)
					require.NoError(t, err)
					doguResource := &v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}
					mck := fake.NewClientBuilder().
						WithScheme(scheme).
						WithObjects(doguResource).
						Build()

					return mck
				},
				doguChangeHandlerFn: func(t *testing.T) DoguUsecase {
					mck := NewMockDoguUsecase(t)
					mck.EXPECT().HandleUntilApplied(testCtx, mock.Anything).Return(0, false, assert.AnError)
					return mck
				},
				doguDeleteHandlerFn: func(t *testing.T) DoguUsecase {
					return NewMockDoguUsecase(t)
				},
				doguInterfaceFn: func(t *testing.T) doguInterface {
					mck := newMockDoguInterface(t)
					mck.EXPECT().UpdateStatusWithRetry(testCtx, mock.Anything, mock.Anything, v1.UpdateOptions{}).Return(&v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}, nil)
					return mck
				},
				eventRecorderFn: func(t *testing.T) eventRecorder {
					mck := newMockEventRecorder(t)
					mck.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")
					return mck
				},
				requeueHandlerV2Fn: func(t *testing.T) RequeueHandlerV2 {
					mck := NewMockRequeueHandlerV2(t)
					mck.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), errors.Join(assert.AnError), time.Duration(0)).Return(controllerruntime.Result{RequeueAfter: requeueTime}, nil)
					return mck
				},
			},
			req:     controllerruntime.Request{NamespacedName: types.NamespacedName{Name: testDoguName}},
			want:    controllerruntime.Result{RequeueAfter: 5 * time.Second},
			wantErr: assert.NoError,
		},
		{
			name: "should succeed to update dogu resource on abort",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					scheme := runtime.NewScheme()
					err := v2.AddToScheme(scheme)
					require.NoError(t, err)
					doguResource := &v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}
					mck := fake.NewClientBuilder().
						WithScheme(scheme).
						WithObjects(doguResource).
						Build()

					return mck
				},
				doguChangeHandlerFn: func(t *testing.T) DoguUsecase {
					mck := NewMockDoguUsecase(t)
					mck.EXPECT().HandleUntilApplied(testCtx, mock.Anything).Return(0, true, nil)
					return mck
				},
				doguDeleteHandlerFn: func(t *testing.T) DoguUsecase {
					return NewMockDoguUsecase(t)
				},
				doguInterfaceFn: func(t *testing.T) doguInterface {
					mck := newMockDoguInterface(t)
					mck.EXPECT().UpdateStatusWithRetry(testCtx, mock.Anything, mock.Anything, v1.UpdateOptions{}).Return(&v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}, nil)
					return mck
				},
				eventRecorderFn: func(t *testing.T) eventRecorder {
					mck := newMockEventRecorder(t)
					mck.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")
					return mck
				},
				requeueHandlerV2Fn: func(t *testing.T) RequeueHandlerV2 {
					mck := NewMockRequeueHandlerV2(t)
					mck.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), nil, time.Duration(0)).Return(controllerruntime.Result{RequeueAfter: 0}, nil)
					return mck
				},
			},
			req:     controllerruntime.Request{NamespacedName: types.NamespacedName{Name: testDoguName}},
			want:    controllerruntime.Result{RequeueAfter: 0},
			wantErr: assert.NoError,
		},
		{
			name: "should succeed to update dogu resource on continue",
			fields: fields{
				clientFn: func(t *testing.T) client.Client {
					scheme := runtime.NewScheme()
					err := v2.AddToScheme(scheme)
					require.NoError(t, err)
					doguResource := &v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}
					mck := fake.NewClientBuilder().
						WithScheme(scheme).
						WithObjects(doguResource).
						Build()

					return mck
				},
				doguChangeHandlerFn: func(t *testing.T) DoguUsecase {
					mck := NewMockDoguUsecase(t)
					mck.EXPECT().HandleUntilApplied(testCtx, mock.Anything).Return(0, false, nil)
					return mck
				},
				doguDeleteHandlerFn: func(t *testing.T) DoguUsecase {
					return NewMockDoguUsecase(t)
				},
				doguInterfaceFn: func(t *testing.T) doguInterface {
					mck := newMockDoguInterface(t)
					mck.EXPECT().UpdateStatusWithRetry(testCtx, mock.Anything, mock.Anything, v1.UpdateOptions{}).Return(&v2.Dogu{ObjectMeta: v1.ObjectMeta{Name: testDoguName}}, nil)
					return mck
				},
				eventRecorderFn: func(t *testing.T) eventRecorder {
					mck := newMockEventRecorder(t)
					mck.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")
					return mck
				},
				requeueHandlerV2Fn: func(t *testing.T) RequeueHandlerV2 {
					mck := NewMockRequeueHandlerV2(t)
					mck.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), nil, time.Duration(0)).Return(controllerruntime.Result{RequeueAfter: 0}, nil)
					return mck
				},
			},
			req:     controllerruntime.Request{NamespacedName: types.NamespacedName{Name: testDoguName}},
			want:    controllerruntime.Result{RequeueAfter: 0},
			wantErr: assert.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var k8sClient K8sClient
			if tt.fields.clientFn != nil {
				k8sClient = tt.fields.clientFn(t)
			}

			var doguChangeHandler DoguInstallOrChangeUseCase
			if tt.fields.doguChangeHandlerFn != nil {
				doguChangeHandler = tt.fields.doguChangeHandlerFn(t)
			}
			var doguDeleteHandler DoguDeleteUseCase
			if tt.fields.doguDeleteHandlerFn != nil {
				doguDeleteHandler = tt.fields.doguDeleteHandlerFn(t)
			}
			var doguV3ChangeHandler DoguV3InstallOrChangeUseCase
			if tt.fields.doguV3ChangeHandlerFn != nil {
				doguV3ChangeHandler = tt.fields.doguV3ChangeHandlerFn(t)
			}
			var doguV3DeleteHandler DoguV3DeleteUseCase
			if tt.fields.doguV3DeleteHandlerFn != nil {
				doguV3DeleteHandler = tt.fields.doguV3DeleteHandlerFn(t)
			}
			var doguClientInterface doguInterface
			if tt.fields.doguInterfaceFn != nil {
				doguClientInterface = tt.fields.doguInterfaceFn(t)
			}
			var requeueHandlerV2 RequeueHandlerV2
			if tt.fields.requeueHandlerV2Fn != nil {
				requeueHandlerV2 = tt.fields.requeueHandlerV2Fn(t)
			}
			var eventRecoder eventRecorder
			if tt.fields.eventRecorderFn != nil {
				eventRecoder = tt.fields.eventRecorderFn(t)
			}

			r := &DoguReconciler{
				client:              k8sClient,
				doguChangeHandler:   doguChangeHandler,
				doguDeleteHandler:   doguDeleteHandler,
				doguV3ChangeHandler: doguV3ChangeHandler,
				doguV3DeleteHandler: doguV3DeleteHandler,
				doguInterface:       doguClientInterface,
				requeueHandlerV2:    requeueHandlerV2,
				eventRecorder:       eventRecoder,
				doguV3Enabled:       tt.fields.doguV3Enabled,
			}
			got, err := r.Reconcile(testCtx, tt.req)
			if !tt.wantErr(t, err, fmt.Sprintf("Reconcile(%v, %v)", testCtx, tt.req)) {
				return
			}
			assert.Equalf(t, tt.want, got, "Reconcile(%v, %v)", testCtx, tt.req)
		})
	}
}

func TestDoguReconciler_webhookRegister(t *testing.T) {
	t.Run("should return error on error registering the webhgook", func(t *testing.T) {
		// given
		managerMock := newMockCtrlManager(t)
		managerMock.EXPECT().GetConfig().Return(nil)
		// produces no kind registered error
		managerMock.EXPECT().GetScheme().Return(&runtime.Scheme{})

		// when
		err := webhookRegister(managerMock)

		// then
		require.ErrorContains(t, err, "failed to setup dogu webhook with manager")
	})
}

func TestDoguV2ConvertsToV3(t *testing.T) {
	v2Dogu := &v2.Dogu{
		ObjectMeta: v1.ObjectMeta{
			Name:        testDoguName,
			Namespace:   testNamespace,
			Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": "v3"},
		},
		Spec: v2.DoguSpec{Name: "official/" + testDoguName},
	}

	v3Dogu := &v3beta1.Dogu{}
	err := v2Dogu.ConvertTo(v3Dogu)

	require.NoError(t, err)
	v3Dogu2 := &v3beta1.Dogu{
		ObjectMeta: v1.ObjectMeta{Name: testDoguName, Namespace: testNamespace, Annotations: map[string]string{}},
		Spec: v3beta1.DoguSpec{
			Name:           testDoguName,
			DoguNamespace:  "official",
			DoguApiVersion: "v3",
		},
	}
	assert.Equal(t, v3Dogu, v3Dogu2)
}

func testDogu(apiVersion v3beta1.DoguApiVersion, generation int64, conditions ...v1.Condition) *v2.Dogu {
	return &v2.Dogu{
		Name:        "ldap",
		Namespace:   "ecosystem",
		Generation:  generation,
		Annotations: map[string]string{"k8s.cloudogu.com/v3beta1-doguApiVersion": string(apiVersion)},
		Status:      v2.DoguStatus{Conditions: conditions},
	}
}

func Test_doguReconcilePredicate_Update(t *testing.T) {
	healthyTrue := v1.Condition{Type: v2.ConditionHealthy, Status: v1.ConditionTrue, Reason: "SomeReason", Message: "all workloads are ready"}
	healthyFalse := v1.Condition{Type: v2.ConditionHealthy, Status: v1.ConditionFalse, Reason: "SomeReason", Message: "deployment ldap is not ready"}

	tests := []struct {
		name   string
		oldObj *v2.Dogu
		newObj *v2.Dogu
		want   bool
	}{
		{
			name:   "should trigger on generation change",
			oldObj: testDogu(v3beta1.DoguApiVersionV2, 1),
			newObj: testDogu(v3beta1.DoguApiVersionV2, 2),
			want:   true,
		},
		{
			name:   "should trigger on Healthy status change of a v3 dogu",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyTrue),
			newObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyFalse),
			want:   true,
		},
		{
			name:   "should trigger if the Healthy condition of a v3 dogu is set for the first time",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1),
			newObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyTrue),
			want:   true,
		},
		{
			name:   "should not trigger on Healthy message-only change of a v3 dogu",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyFalse),
			newObj: testDogu(v3beta1.DoguApiVersionV3, 1, v1.Condition{Type: v2.ConditionHealthy, Status: v1.ConditionFalse, Reason: "SomeReason", Message: "other message"}),
			want:   false,
		},
		{
			name:   "should not trigger on Healthy status change of a v2 dogu",
			oldObj: testDogu(v3beta1.DoguApiVersionV2, 1, healthyTrue),
			newObj: testDogu(v3beta1.DoguApiVersionV2, 1, healthyFalse),
			want:   false,
		},
		{
			name:   "should not trigger on unrelated status change of a v3 dogu",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyTrue, v1.Condition{Type: v2.ConditionReady, Status: v1.ConditionFalse, Reason: "SomeReason", Message: ""}),
			newObj: testDogu(v3beta1.DoguApiVersionV3, 1, healthyTrue, v1.Condition{Type: v2.ConditionReady, Status: v1.ConditionTrue, Reason: "SomeReason", Message: ""}),
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := predicate.Or(predicate.GenerationChangedPredicate{}, predicate.Funcs{UpdateFunc: v3HealthyStatusChanged}).Update(event.UpdateEvent{ObjectOld: tt.oldObj, ObjectNew: tt.newObj})

			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_v3UserAnnotationChanged(t *testing.T) {
	withAnnotations := func(dogu *v2.Dogu, annotations map[string]string) *v2.Dogu {
		for key, value := range annotations {
			dogu.Annotations[key] = value
		}
		return dogu
	}
	accepted := "k8s.cloudogu.com/migration-accepted-app-version"

	tests := []struct {
		name   string
		oldObj *v2.Dogu
		newObj *v2.Dogu
		want   bool
	}{
		{
			name:   "should trigger if a user annotation of a v3 dogu is added",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{accepted: "2.4.49"}),
			want:   true,
		},
		{
			name:   "should trigger if a user annotation of a v3 dogu is changed",
			oldObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{accepted: "2.4.49"}),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{accepted: "2.4.50"}),
			want:   true,
		},
		{
			name:   "should trigger if a user annotation of a v3 dogu is removed",
			oldObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{"k8s.cloudogu.com/dev-chart-url": "oci://registry/nexus"}),
			newObj: testDogu(v3beta1.DoguApiVersionV3, 1),
			want:   true,
		},
		{
			name:   "should trigger if a user annotation of a v3 dogu is set to an empty value",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{"k8s.cloudogu.com/dev-chart-insecure": ""}),
			want:   true,
		},
		{
			name:   "should not trigger if the user annotations of a v3 dogu are unchanged",
			oldObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{accepted: "2.4.49"}),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{accepted: "2.4.49"}),
			want:   false,
		},
		{
			name:   "should not trigger on a changed v3 status annotation",
			oldObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{"k8s.cloudogu.com/v3beta1-status-appVersion": "2.4.48"}),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{"k8s.cloudogu.com/v3beta1-status-appVersion": "2.4.49"}),
			want:   false,
		},
		{
			name:   "should not trigger on other annotations",
			oldObj: testDogu(v3beta1.DoguApiVersionV3, 1),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV3, 1), map[string]string{"kubectl.kubernetes.io/last-applied-configuration": "{}"}),
			want:   false,
		},
		{
			name:   "should not trigger on user annotations of a v2 dogu",
			oldObj: testDogu(v3beta1.DoguApiVersionV2, 1),
			newObj: withAnnotations(testDogu(v3beta1.DoguApiVersionV2, 1), map[string]string{accepted: "2.4.49"}),
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v3UserAnnotationChanged(event.UpdateEvent{ObjectOld: tt.oldObj, ObjectNew: tt.newObj})

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDoguReconciler_Reconcile_Downgrade(t *testing.T) {
	testRequest := controllerruntime.Request{Name: testDoguName, Namespace: testNamespace}

	t.Run("should refuse a v2 dogu that has been installed as v3 dogu", func(t *testing.T) {
		dogu := &v2.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v2.DoguSpec{Name: "official/" + testDoguName}}
		helmRelease := &helmv2.HelmRelease{Name: testDoguName, Namespace: testNamespace}
		updatedDogu := dogu.DeepCopy()
		expectedMessage := "The dogu has been installed as v3 dogu, a downgrade to v2 is not allowed."

		k8sClient := downgradeTestClient(t, dogu, helmRelease)

		recorder := newMockEventRecorder(t)
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeWarning, ReasonDowngradeNotAllowed, expectedMessage)

		doguClient := newMockDoguInterface(t)
		var readyCondition *v1.Condition
		doguClient.EXPECT().UpdateStatusWithRetry(testCtx, mock.AnythingOfType("*v2.Dogu"), mock.Anything, v1.UpdateOptions{}).
			Run(func(_ context.Context, _ *v2.Dogu, modifyStatusFn func(v2.DoguStatus) v2.DoguStatus, _ v1.UpdateOptions) {
				status := modifyStatusFn(v2.DoguStatus{})
				readyCondition = meta.FindStatusCondition(status.Conditions, v2.ConditionReady)
			}).
			Return(updatedDogu, nil)

		r := &DoguReconciler{
			client:            k8sClient,
			doguChangeHandler: NewMockDoguUsecase(t),
			doguInterface:     doguClient,
			eventRecorder:     recorder,
			doguV3Enabled:     true,
		}

		got, err := r.Reconcile(testCtx, testRequest)

		require.NoError(t, err)
		assert.Equal(t, controllerruntime.Result{}, got)
		require.NotNil(t, readyCondition)
		assert.Equal(t, v1.ConditionFalse, readyCondition.Status)
		assert.Equal(t, ReasonDowngradeNotAllowed, readyCondition.Reason)
		assert.Equal(t, expectedMessage, readyCondition.Message)
	})

	t.Run("should reconcile a v2 dogu without HelmRelease", func(t *testing.T) {
		dogu := &v2.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v2.DoguSpec{Name: "official/" + testDoguName}}
		updatedDogu := dogu.DeepCopy()

		k8sClient := downgradeTestClient(t, dogu)

		recorder := newMockEventRecorder(t)
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")

		changeHandler := NewMockDoguUsecase(t)
		changeHandler.EXPECT().HandleUntilApplied(testCtx, mock.AnythingOfType("*v2.Dogu")).Return(0, true, nil)

		doguClient := newMockDoguInterface(t)
		doguClient.EXPECT().UpdateStatusWithRetry(testCtx, mock.AnythingOfType("*v2.Dogu"), mock.Anything, v1.UpdateOptions{}).Return(updatedDogu, nil)

		requeueHandler := NewMockRequeueHandlerV2(t)
		requeueHandler.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), nil, time.Duration(0)).Return(controllerruntime.Result{}, nil)

		r := &DoguReconciler{
			client:            k8sClient,
			doguChangeHandler: changeHandler,
			doguInterface:     doguClient,
			requeueHandlerV2:  requeueHandler,
			eventRecorder:     recorder,
			doguV3Enabled:     true,
		}

		got, err := r.Reconcile(testCtx, testRequest)

		require.NoError(t, err)
		assert.Equal(t, controllerruntime.Result{}, got)
	})

	t.Run("should not look for a HelmRelease if dogu v3 is disabled", func(t *testing.T) {
		dogu := &v2.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v2.DoguSpec{Name: "official/" + testDoguName}}
		helmRelease := &helmv2.HelmRelease{Name: testDoguName, Namespace: testNamespace}
		updatedDogu := dogu.DeepCopy()

		k8sClient := downgradeTestClient(t, dogu, helmRelease)

		recorder := newMockEventRecorder(t)
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")

		changeHandler := NewMockDoguUsecase(t)
		changeHandler.EXPECT().HandleUntilApplied(testCtx, mock.AnythingOfType("*v2.Dogu")).Return(0, true, nil)

		doguClient := newMockDoguInterface(t)
		doguClient.EXPECT().UpdateStatusWithRetry(testCtx, mock.AnythingOfType("*v2.Dogu"), mock.Anything, v1.UpdateOptions{}).Return(updatedDogu, nil)

		requeueHandler := NewMockRequeueHandlerV2(t)
		requeueHandler.EXPECT().Handle(testCtx, mock.AnythingOfType("*v2.Dogu"), nil, time.Duration(0)).Return(controllerruntime.Result{}, nil)

		r := &DoguReconciler{
			client:            k8sClient,
			doguChangeHandler: changeHandler,
			doguInterface:     doguClient,
			requeueHandlerV2:  requeueHandler,
			eventRecorder:     recorder,
		}

		got, err := r.Reconcile(testCtx, testRequest)

		require.NoError(t, err)
		assert.Equal(t, controllerruntime.Result{}, got)
	})

	t.Run("should not refuse the deletion of a dogu with HelmRelease", func(t *testing.T) {
		dogu := &v2.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v2.DoguSpec{Name: "official/" + testDoguName}}
		dogu.DeletionTimestamp = new(v1.Now())
		dogu.Finalizers = []string{"k8s.cloudogu.com/dogu-cleanup"}
		helmRelease := &helmv2.HelmRelease{Name: testDoguName, Namespace: testNamespace}

		k8sClient := downgradeTestClient(t, dogu, helmRelease)

		recorder := newMockEventRecorder(t)
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")

		deleteHandler := NewMockDoguUsecase(t)
		deleteHandler.EXPECT().HandleUntilApplied(testCtx, mock.AnythingOfType("*v2.Dogu")).Return(0, true, nil)

		r := &DoguReconciler{
			client:            k8sClient,
			doguDeleteHandler: deleteHandler,
			eventRecorder:     recorder,
			doguV3Enabled:     true,
		}

		got, err := r.Reconcile(testCtx, testRequest)

		require.NoError(t, err)
		assert.Equal(t, controllerruntime.Result{}, got)
	})

	t.Run("should return error if the HelmRelease cannot be read", func(t *testing.T) {
		dogu := &v2.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v2.DoguSpec{Name: "official/" + testDoguName}}

		scheme := runtime.NewScheme()
		require.NoError(t, v2.AddToScheme(scheme))
		require.NoError(t, helmv2.AddToScheme(scheme))

		failingHelmReleaseGet := interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*helmv2.HelmRelease); ok {
					return assert.AnError
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}

		k8sClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(dogu).WithInterceptorFuncs(failingHelmReleaseGet).Build()

		recorder := newMockEventRecorder(t)
		recorder.EXPECT().Event(mock.AnythingOfType("*v2.Dogu"), v3.EventTypeNormal, ReasonReconcileStarted, "reconciliation started")

		r := &DoguReconciler{
			client:            k8sClient,
			doguChangeHandler: NewMockDoguUsecase(t),
			eventRecorder:     recorder,
			doguV3Enabled:     true,
		}

		got, err := r.Reconcile(testCtx, testRequest)

		assert.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, `failed to get HelmRelease of dogu "test"`)
		assert.Equal(t, controllerruntime.Result{}, got)
	})
}

func downgradeTestClient(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, v2.AddToScheme(scheme))
	require.NoError(t, helmv2.AddToScheme(scheme))
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
}
