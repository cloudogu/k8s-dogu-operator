package migration

import (
	"context"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/migration"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type MigrationDetector interface {
	Detect(ctx context.Context, dogu *v3beta1.Dogu) (migration.State, error)
}

type ChartService interface {
	HasMigrationJob(ctx context.Context, dogu *v3beta1.Dogu) (bool, error)
}

type JobMonitor interface {
	Status(ctx context.Context, dogu *v3beta1.Dogu) (migration.JobsStatus, error)
}

type ResourceFinder interface {
	FindV2Resources(ctx context.Context, doguRef v1.ObjectReference) ([]client.Object, error)
}

type EventRecorder interface {
	Event(object runtime.Object, eventtype, reason, message string)
}

type K8sClient interface {
	client.Client
}

type ChartAppVersionReader interface {
	AppVersion(ctx context.Context, dogu *v3beta1.Dogu) (string, error)
}
