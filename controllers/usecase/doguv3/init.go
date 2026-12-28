package doguv3

import (
	"fmt"

	"github.com/cloudogu/k8s-dogu-operator/v3/controllers"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/config"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/deletion"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/install"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/migration"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/charts"
	dogumigration "github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/migration"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/pvc"
	doguupgrade "github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/workloads"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/flux"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/registry"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// NewDoguV3UseCases assembles the DoguV3 install-or-change, migration and delete use-cases from the shared
// infrastructure fx provides. It performs the cluster capability discovery and dogu-registry
// client construction eagerly, so a failure here aborts operator startup (fail-fast).
func NewDoguV3UseCases(
	k8sClient client.Client,
	apiReader client.Reader, // for uncached reading
	recorder record.EventRecorder,
	restConfig *rest.Config,
	clientSet kubernetes.Interface,
	operatorConfig *config.OperatorConfig,
) (controllers.DoguV3InstallOrChangeUseCase, controllers.DoguV3DeleteUseCase, error) {
	registryReader, err := registry.NewDoguRegistryReader(operatorConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build v3 dogu registry reader: %w", err)
	}

	capabilities, err := charts.NewCapabilities(clientSet)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to discover chart capabilities: %w", err)
	}

	releaseReader := flux.NewHelmReleaseReader(k8sClient, clientSet)
	chartService := charts.NewService(charts.NewChartProvider(k8sClient, charts.NewHTTPClient()), restConfig, capabilities, releaseReader)
	// All steps assemble the values with the upgrade value, so the pending check compares the values EnsureHelmReleaseStep applies.
	// The migration chains its job values on top of it, where the upgrade value is empty, as there is no v3 release yet.
	upgradeDetector := doguupgrade.NewDetector(k8sClient)
	assembler := doguupgrade.NewValuesAssembler(values.NewAssembler(k8sClient), upgradeDetector, chartService)
	resolver := values.NewResolver(chartService, assembler)
	renderer := charts.NewDoguRenderer(resolver, chartService)
	resizeChecker := pvc.NewResizeChecker(k8sClient)

	finalizerStep := install.NewCreateFinalizerStep(k8sClient)
	ociStep := install.NewEnsureOCIRepositoryStep(k8sClient, registryReader, recorder, operatorConfig.DoguV3DevChartsEnabled)
	waitStep := install.NewWaitForOCIRepositoryReadyStep(k8sClient, recorder)
	validateStep := install.NewValidateChartStep(chartService, resolver, resizeChecker, k8sClient)
	// The resize planner reads the suspension uncached, so that it sees the suspension of the same reconcile.
	uncachedReleaseReader := flux.NewHelmReleaseReader(apiReader, clientSet)
	resizePlanner := pvc.NewVolumeResizePlanner(renderer, resizeChecker, uncachedReleaseReader, operatorConfig.OfflineVolumeExpansion)
	requestVolumeResizeStep := install.NewRequestVolumeResizeStep(resizePlanner, apiReader, k8sClient, recorder)
	// The upgrade suspension reads the HelmRelease uncached: a cache that has not seen the target version requested by
	// EnsureHelmReleaseStep yet would suspend the upgrade Flux has just started.
	upgradeSuspendPredicate := doguupgrade.NewSuspendPredicate(doguupgrade.NewDetector(apiReader))
	// The early instance suspends for an outstanding upgrade before the OCIRepository serves the new chart; otherwise it
	// leaves the Suspended condition to the later instance, so both do not overwrite each other on every reconcile.
	// The later instance asks the upgrade predicate first as well, so it reports the same reason while the upgrade is
	// prepared over several reconciles, e.g. while its workloads scale down.
	upgradeSuspendStep := install.NewSuspendHelmReleaseStep(k8sClient, recorder, install.WithSuspendPredicates(upgradeSuspendPredicate), install.WithConditionOnSuspendOnly())
	suspendStep := install.NewSuspendHelmReleaseStep(k8sClient, recorder, install.WithSuspendPredicates(upgradeSuspendPredicate, pvc.NewResizeSuspendPredicate(resizePlanner)))
	scaleSelectorReader := doguupgrade.NewScaleSelectorReader(upgradeDetector, chartService)
	scaleDownForUpgradeStep := install.NewScaleDownForUpgradeStep(upgradeDetector, scaleSelectorReader, workloads.NewDiscovery(k8sClient), workloads.NewScaler(k8sClient), recorder)
	helmOptionsModifier := doguupgrade.NewHelmOptionsModifier(upgradeDetector, chartService)
	helmReleaseStep := install.NewEnsureHelmReleaseStep(k8sClient, operatorConfig, resolver, recorder, install.WithReleaseModifier(helmOptionsModifier))
	helmReleaseStatusStep := install.NewHelmReleaseStatusStep(k8sClient, resolver, operatorConfig, releaseReader, recorder)
	exportModeStep := install.NewExportModeStep(k8sClient, recorder)
	updatePendingStep := install.NewUpdatePendingStep(k8sClient)
	volumeStatusStep := install.NewVolumeStatusStep(renderer, workloads.NewDiscovery(k8sClient), k8sClient, recorder)
	descriptorStep := install.NewDescriptorStep(chartService, k8sClient)

	unsuspendStep := deletion.NewUnsuspendHelmReleaseStep(k8sClient, recorder)
	deleteHelmReleaseStep := deletion.NewDeleteHelmReleaseStep(k8sClient, recorder)
	deleteOCIRepositoryStep := deletion.NewDeleteOCIRepositoryStep(k8sClient, recorder)
	removeFinalizerStep := deletion.NewRemoveFinalizerStep(k8sClient)

	detector := dogumigration.NewDetector(k8sClient)
	resourceFinder := dogumigration.NewV2ResourceFinder(k8sClient)
	migrationPreconditionsStep := migration.NewMigrationPreconditionsStep(detector, recorder)
	migrationVersionStep := migration.NewMigrationVersionStep(detector, chartService, recorder)
	migrationSecretStep := migration.NewMigrationSecretStep(k8sClient, recorder)
	cleanupV2ResourcesStep := migration.NewCleanupV2ResourcesStep(k8sClient, resourceFinder, recorder)
	migrateDoguPVCStep := migration.NewMigrateDoguPVCStep(k8sClient, recorder)
	prepareMigrationJobsStep := migration.NewPrepareMigrationJobsStep(k8sClient, chartService, recorder, operatorConfig.NetworkPoliciesEnabled)
	migrationResolver := values.NewResolver(chartService, dogumigration.NewJobValuesAssembler(assembler, chartService))
	migrationHelmReleaseStep := install.NewEnsureHelmReleaseStep(k8sClient, operatorConfig, migrationResolver, recorder, install.WithoutWait())
	jobMonitor := dogumigration.NewJobMonitor(k8sClient, operatorConfig.MigrationJobStartTimeout, operatorConfig.MigrationJobCompletionTimeout)
	migrationJobStep := migration.NewMigrationJobStep(chartService, jobMonitor, recorder)
	migrationCleanupStep := migration.NewMigrationCleanupStep(k8sClient, recorder)

	upgradeValidator := doguupgrade.NewValidator(upgradeDetector, registryReader)
	validateUpgradeStep := upgrade.NewValidateUpgradeStep(upgradeValidator, k8sClient, recorder, operatorConfig.DoguV3DevChartsEnabled)

	installUseCase := NewDoguInstallOrChangeUseCase(finalizerStep, validateUpgradeStep, upgradeSuspendStep, ociStep, waitStep, validateStep, suspendStep, scaleDownForUpgradeStep, requestVolumeResizeStep, helmReleaseStep, helmReleaseStatusStep, updatePendingStep, exportModeStep, volumeStatusStep, descriptorStep, k8sClient, recorder)
	migrationUseCase := NewDoguMigrationUseCase(finalizerStep, migrationPreconditionsStep, ociStep, waitStep, validateStep, migrationVersionStep, migrationSecretStep, migrateDoguPVCStep, cleanupV2ResourcesStep, prepareMigrationJobsStep, migrationHelmReleaseStep, migrationJobStep, migrationCleanupStep, k8sClient, recorder)
	deleteUseCase := NewDoguDeleteUseCase(unsuspendStep, deleteHelmReleaseStep, deleteOCIRepositoryStep, removeFinalizerStep, k8sClient, recorder)

	changeHandler := NewDoguChangeHandler(detector, installUseCase, migrationUseCase)

	return changeHandler, deleteUseCase, nil
}
