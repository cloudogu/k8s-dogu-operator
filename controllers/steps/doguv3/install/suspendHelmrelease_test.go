package install

import (
	"context"
	"errors"
	"testing"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestSuspendHelmReleaseStep_Run(t *testing.T) {
	matching := suspension.Decision{Suspend: true, Reason: "SomeReason", Message: "some message"}

	tests := []suspendHelmReleaseRunCase{
		{
			name:       "continue when HelmRelease does not exist",
			wantResult: stepsv3.Continue(),
		},
		{
			name:            "suspend for paused Dogu without asking predicates",
			existingRelease: true,
			doguPaused:      true,
			wantResult:      stepsv3.Continue(),
			wantSuspended:   true,
			wantReason:      doguv3.ReasonReconciliationPaused,
			wantMessage:     messageReconciliationPaused,
		},
		{
			name:            "suspend for stopped Dogu without asking predicates",
			existingRelease: true,
			doguStopped:     true,
			wantResult:      stepsv3.Continue(),
			wantSuspended:   true,
			wantReason:      doguv3.ReasonDoguStopped,
			wantMessage:     messageDoguStopped,
		},
		{
			name:             "update condition when already suspended for a Dogu pause",
			existingRelease:  true,
			alreadySuspended: true,
			doguPaused:       true,
			wantResult:       stepsv3.Continue(),
			wantSuspended:    true,
			wantReason:       doguv3.ReasonReconciliationPaused,
			wantMessage:      messageReconciliationPaused,
		},
		{
			name:            "suspend with the reason of the first matching predicate",
			existingRelease: true,
			decisions:       []suspension.Decision{{}, matching, {Suspend: true, Reason: "OtherReason"}},
			wantResult:      stepsv3.Continue(),
			wantSuspended:   true,
			wantReason:      "SomeReason",
			wantMessage:     "some message",
		},
		{
			name:            "stay resumed when no predicate matches",
			existingRelease: true,
			decisions:       []suspension.Decision{{}, {}},
			wantResult:      stepsv3.Continue(),
			wantReason:      doguv3.ReasonNotSuspended,
			wantMessage:     messageNotSuspended,
		},
		{
			name:            "stay resumed without predicates",
			existingRelease: true,
			wantResult:      stepsv3.Continue(),
			wantReason:      doguv3.ReasonNotSuspended,
			wantMessage:     messageNotSuspended,
		},
		{
			name:             "leave the resume to the HelmRelease step when the suspension reason has disappeared",
			existingRelease:  true,
			alreadySuspended: true,
			decisions:        []suspension.Decision{{}},
			wantResult:       stepsv3.Continue(),
			// setting suspend to false is done automatically by the helm release step
			wantSuspended: true,
			wantReason:    doguv3.ReasonNotSuspended,
			wantMessage:   messageNotSuspended,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runSuspendHelmReleaseCase(t, test)
		})
	}
}

type suspendHelmReleaseRunCase struct {
	name             string
	existingRelease  bool
	alreadySuspended bool
	doguPaused       bool
	doguStopped      bool
	// decisions of the configured predicates, in order
	decisions     []suspension.Decision
	wantResult    stepsv3.StepResult
	wantSuspended bool
	wantReason    string
	wantMessage   string
}

func runSuspendHelmReleaseCase(t *testing.T, test suspendHelmReleaseRunCase) {
	t.Helper()
	dogu := newSuspendTestDogu()
	dogu.Spec.PauseReconciliation = test.doguPaused
	dogu.Spec.Stopped = test.doguStopped

	k8sClient := newSuspendRunTestClient(t, dogu, test.existingRelease, test.alreadySuspended)
	step := NewSuspendHelmReleaseStep(k8sClient, nil, WithSuspendPredicates(newSuspendRunPredicates(t, dogu, test)...))

	result := step.Run(t.Context(), dogu)

	assert.Equal(t, test.wantResult, result)
	assertSuspendRunResult(t, k8sClient, dogu, test)
}

// newSuspendRunPredicates expects the predicates to be asked in order until the first one decides to suspend.
func newSuspendRunPredicates(t *testing.T, dogu *doguv3.Dogu, test suspendHelmReleaseRunCase) []suspendPredicate {
	t.Helper()
	asked := test.existingRelease && !test.doguPaused && !test.doguStopped
	predicates := make([]suspendPredicate, 0, len(test.decisions))
	for _, decision := range test.decisions {
		predicate := newMockSuspendPredicate(t)
		if asked {
			predicate.EXPECT().ShouldSuspend(mock.Anything, dogu).Return(decision, nil)
			asked = !decision.Suspend
		}
		predicates = append(predicates, predicate)
	}
	return predicates
}

func newSuspendRunTestClient(t *testing.T, dogu *doguv3.Dogu, existingRelease, alreadySuspended bool) client.Client {
	objects := []client.Object{dogu}
	if existingRelease {
		objects = append(objects, &flux.HelmRelease{
			Name: dogu.Spec.Name, Namespace: dogu.Namespace,
			Spec: flux.HelmReleaseSpec{Suspend: alreadySuspended},
		})
	}
	return newSuspendTestClient(t, objects...)
}

func assertSuspendRunResult(t *testing.T, k8sClient client.Client, dogu *doguv3.Dogu, test suspendHelmReleaseRunCase) {
	t.Helper()
	release := &flux.HelmRelease{}
	err := k8sClient.Get(t.Context(), client.ObjectKey{Namespace: dogu.Namespace, Name: dogu.Spec.Name}, release)
	if !test.existingRelease {
		assert.True(t, apierrors.IsNotFound(err))
		return
	}
	require.NoError(t, err)
	assert.Equal(t, test.wantSuspended, release.Spec.Suspend)
	status := metav1.ConditionFalse
	if test.wantReason != doguv3.ReasonNotSuspended {
		status = metav1.ConditionTrue
	}
	assertSuspendTestConditionWithStatus(t, k8sClient, dogu, test.wantReason, status, test.wantMessage)
}

func TestSuspendHelmReleaseStep_RunWithConditionOnSuspendOnly(t *testing.T) {
	t.Run("leaves the condition of another instance untouched without a reason to suspend", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		dogu.Status.Conditions = []metav1.Condition{{Type: doguv3.ConditionSuspended, Status: metav1.ConditionTrue, Reason: "OtherReason", Message: "other message", ObservedGeneration: dogu.Generation}}
		k8sClient := newSuspendRunTestClient(t, dogu, true, true)
		notMatching := newMockSuspendPredicate(t)
		notMatching.EXPECT().ShouldSuspend(mock.Anything, dogu).Return(suspension.Decision{}, nil)

		result := NewSuspendHelmReleaseStep(k8sClient, nil, WithSuspendPredicates(notMatching), WithConditionOnSuspendOnly()).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), result)
		assertSuspendTestReleaseSuspended(t, k8sClient, dogu, true)
		assertSuspendTestConditionWithStatus(t, k8sClient, dogu, "OtherReason", metav1.ConditionTrue, "other message")
	})

	t.Run("suspends and sets the condition for a matching predicate", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		k8sClient := newSuspendRunTestClient(t, dogu, true, false)
		matching := newMockSuspendPredicate(t)
		matching.EXPECT().ShouldSuspend(mock.Anything, dogu).Return(suspension.Decision{Suspend: true, Reason: "SomeReason", Message: "some message"}, nil)

		result := NewSuspendHelmReleaseStep(k8sClient, nil, WithSuspendPredicates(matching), WithConditionOnSuspendOnly()).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), result)
		assertSuspendTestReleaseSuspended(t, k8sClient, dogu, true)
		assertSuspendTestConditionWithStatus(t, k8sClient, dogu, "SomeReason", metav1.ConditionTrue, "some message")
	})
}

func TestSuspendHelmReleaseStep_RunErrors(t *testing.T) {
	t.Run("requeue when reading HelmRelease fails", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		k8sClient := fake.NewClientBuilder().
			WithScheme(newSuspendTestScheme(t)).
			WithInterceptorFuncs(interceptor.Funcs{
				Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
					return errors.New("get failed")
				},
			}).
			Build()

		step := NewSuspendHelmReleaseStep(k8sClient, nil)
		result := step.Run(t.Context(), dogu)

		require.Error(t, result.Err)
		assert.Equal(t, doguv3.ReasonInstalling, result.ReadyReason)
	})

	t.Run("requeue when a predicate fails", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		k8sClient := newSuspendRunTestClient(t, dogu, true, false)
		failing := newMockSuspendPredicate(t)
		failing.EXPECT().ShouldSuspend(mock.Anything, dogu).Return(suspension.Decision{}, errors.New("predicate failed"))
		notAsked := newMockSuspendPredicate(t)

		result := NewSuspendHelmReleaseStep(k8sClient, nil, WithSuspendPredicates(failing, notAsked)).Run(t.Context(), dogu)

		require.ErrorContains(t, result.Err, "failed to decide on suspending HelmRelease: predicate failed")
		assert.Equal(t, doguv3.ReasonInstalling, result.ReadyReason)
		assertSuspendTestReleaseSuspended(t, k8sClient, dogu, false)
	})
}

func assertSuspendTestReleaseSuspended(t *testing.T, k8sClient client.Client, dogu *doguv3.Dogu, suspended bool) {
	t.Helper()
	release := &flux.HelmRelease{}
	require.NoError(t, k8sClient.Get(t.Context(), client.ObjectKey{Namespace: dogu.Namespace, Name: dogu.Spec.Name}, release))
	assert.Equal(t, suspended, release.Spec.Suspend)
}

func TestSuspendHelmReleaseStep_existingHelmRelease(t *testing.T) {
	t.Run("returns nil when HelmRelease is not found", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		step := NewSuspendHelmReleaseStep(newSuspendTestClient(t), nil)

		release, err := step.existingHelmRelease(t.Context(), dogu)

		require.NoError(t, err)
		assert.Nil(t, release)
	})

	t.Run("returns the existing HelmRelease", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		expected := &flux.HelmRelease{Name: dogu.Spec.Name, Namespace: dogu.Namespace}
		step := NewSuspendHelmReleaseStep(newSuspendTestClient(t, expected), nil)

		release, err := step.existingHelmRelease(t.Context(), dogu)

		require.NoError(t, err)
		assert.Equal(t, expected, release)
	})

	t.Run("wraps client errors", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		clientWithError := fake.NewClientBuilder().
			WithScheme(newSuspendTestScheme(t)).
			WithInterceptorFuncs(interceptor.Funcs{
				Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
					return errors.New("get failed")
				},
			}).
			Build()
		step := NewSuspendHelmReleaseStep(clientWithError, nil)

		release, err := step.existingHelmRelease(t.Context(), dogu)

		require.ErrorContains(t, err, "failed to get HelmRelease")
		assert.NotNil(t, release)
	})
}

func TestSuspendHelmReleaseStep_ChangeSuspendValueOfHelmRelease(t *testing.T) {
	t.Run("updates the suspend value", func(t *testing.T) {
		tests := []struct {
			name    string
			initial bool
			desired bool
		}{
			{name: "sets suspend", initial: false, desired: true},
			{name: "clears suspend", initial: true, desired: false},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				dogu := newSuspendTestDogu()
				release := &flux.HelmRelease{
					Name: dogu.Spec.Name, Namespace: dogu.Namespace,
					Spec: flux.HelmReleaseSpec{Suspend: test.initial},
				}
				k8sClient := newSuspendTestClient(t, release)
				step := NewSuspendHelmReleaseStep(k8sClient, nil)

				err := step.setSuspendValueOfHelmRelease(t.Context(), release, test.desired)

				require.NoError(t, err)
				updated := &flux.HelmRelease{}
				require.NoError(t, k8sClient.Get(t.Context(), client.ObjectKeyFromObject(release), updated))
				if test.desired {
					// setting suspend to false is done automatically by the helm release step
					assert.True(t, updated.Spec.Suspend)
				}
				assert.Equal(t, test.initial, release.Spec.Suspend)
			})
		}
	})

	t.Run("wraps patch errors", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		clientWithError := fake.NewClientBuilder().
			WithScheme(newSuspendTestScheme(t)).
			WithObjects(&flux.HelmRelease{ObjectMeta: metav1.ObjectMeta{Name: dogu.Spec.Name, Namespace: dogu.Namespace}}).
			WithInterceptorFuncs(interceptor.Funcs{
				Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
					return errors.New("patch failed")
				},
			}).
			Build()
		step := NewSuspendHelmReleaseStep(clientWithError, nil)

		err := step.setSuspendValueOfHelmRelease(t.Context(), &flux.HelmRelease{
			Name: dogu.Spec.Name, Namespace: dogu.Namespace,
		}, true)

		require.ErrorContains(t, err, "failed to suspend HelmRelease")
	})
}

func TestSuspendHelmReleaseStep_setSuspendedConditionOnDoguCR(t *testing.T) {
	tests := []struct {
		name    string
		reason  string
		message string
		status  metav1.ConditionStatus
	}{
		{
			name:    "sets true condition for a suspension reason",
			reason:  doguv3.ReasonDoguStopped,
			message: messageDoguStopped,
			status:  metav1.ConditionTrue,
		},
		{
			name:    "sets false condition when no reason remains",
			reason:  doguv3.ReasonNotSuspended,
			message: messageNotSuspended,
			status:  metav1.ConditionFalse,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dogu := newSuspendTestDogu()
			k8sClient := newSuspendTestClient(t, dogu)
			step := NewSuspendHelmReleaseStep(k8sClient, nil)
			targetState := desiredState{
				suspendHelmRelease: test.status == metav1.ConditionTrue,
				reason:             test.reason,
				message:            test.message,
			}

			err := step.setSuspendedConditionOnDoguCR(t.Context(), dogu, targetState)

			require.NoError(t, err)
			assertSuspendTestConditionWithStatus(t, k8sClient, dogu, test.reason, test.status, test.message)
		})
	}

	t.Run("wraps status update errors", func(t *testing.T) {
		dogu := newSuspendTestDogu()
		k8sClient := fake.NewClientBuilder().
			WithScheme(newSuspendTestScheme(t)).
			WithObjects(dogu).
			WithStatusSubresource(&doguv3.Dogu{}).
			WithInterceptorFuncs(interceptor.Funcs{
				SubResourceUpdate: func(context.Context, client.Client, string, client.Object, ...client.SubResourceUpdateOption) error {
					return errors.New("status update failed")
				},
			}).
			Build()
		step := NewSuspendHelmReleaseStep(k8sClient, nil)

		err := step.setSuspendedConditionOnDoguCR(t.Context(), dogu, desiredState{suspendHelmRelease: true, reason: doguv3.ReasonDoguStopped, message: messageDoguStopped})

		require.ErrorContains(t, err, "failed to update Dogu suspended condition")
	})
}

func newSuspendTestDogu() *doguv3.Dogu {
	return &doguv3.Dogu{
		Name: "dogu-resource", Namespace: "dogu-operator", Generation: 3,
		Spec: doguv3.DoguSpec{
			Name:          "my-dogu",
			DoguNamespace: "dogu-space",
		},
	}
}

func newSuspendTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, corev1.AddToScheme(scheme))
	require.NoError(t, doguv3.AddToScheme(scheme))
	require.NoError(t, flux.AddToScheme(scheme))
	return scheme
}

func newSuspendTestClient(t *testing.T, objects ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().
		WithScheme(newSuspendTestScheme(t)).
		WithObjects(objects...).
		WithStatusSubresource(&doguv3.Dogu{}).
		Build()
}

func assertSuspendTestConditionWithStatus(t *testing.T, k8sClient client.Client, dogu *doguv3.Dogu, reason string, status metav1.ConditionStatus, message string) {
	t.Helper()
	updated := &doguv3.Dogu{}
	require.NoError(t, k8sClient.Get(t.Context(), client.ObjectKeyFromObject(dogu), updated))
	condition := apimeta.FindStatusCondition(updated.Status.Conditions, doguv3.ConditionSuspended)
	require.NotNil(t, condition)
	assert.Equal(t, status, condition.Status)
	assert.Equal(t, reason, condition.Reason)
	assert.Equal(t, message, condition.Message)
	assert.Equal(t, dogu.Generation, condition.ObservedGeneration)
}
