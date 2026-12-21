# k8s-dogu-operator Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]
### Changed
- [#430] Extend the docs of the v2 to v3 migration

### Added
- [#428] Migrate the status of dogu CRs on migration from dogu API version v2 to v3
- [#428] Improve migration between v2 and v3beta1 view of dogu CRs
- [#433] Report the descriptor of the installed version of a v3 dogu as JSON in `status.descriptor`
- [#436] Annotate v3 dogu pods in Deployments, StatefulSets and DaemonSets for timezone injection without changing which pods Services or NetworkPolicies select.
- [#436] Check timezone injection before creating the operator Deployment when Core supplies a `timezoneProbe`, including retries after an interrupted installation.

### Changed
- [#433] upgrade to Helm v4
- [#436] Require `k8s-dogu-operator-crd` 3.8.0 or newer within 3.x for `status.descriptor`.

### Fixed
- [#428] Fixed some Ready reasons, which were not always as intended

## [v3.40.1] - 2026-12-09
### Fixed
- [#429] Accept unbound PVCs at the desired size, e.g. restored PVCs that wait for their workload, instead of blocking the dogu installation
### Added
- [#424] Add documentation about debugging V3 dogus 

## [v3.40.0] - 2026-12-04
### Added
- [#411] Detect and validate dogu v3 upgrades
- [#416] Scale down the workloads of a v3 dogu before the upgrade
- [#416] Suspend the HelmRelease of a v3 dogu while its upgrade is prepared
- [#420] Apply dogu v3 upgrade config: the value `upgrade` tells the chart to run its upgrade migration
- [#422] Operation docs for dogu v3 upgrades

### Fixed
- [#420] Wait until the OCIRepository of a v3 dogu has processed its current generation instead of logging reconciler errors after a version change
- [#420] Set the condition `Suspended` of v3 dogus to unknown when the operator shuts down, like all other conditions

## [v3.39.2] - 2026-11-27
### Fixed
- [#412] Migrate v2 dogus without a volume to v3

## [v3.39.1] - 2026-11-19
### Added
- [#402] Operations documentation for installing, configuring, stopping and restarting v3 dogus
- [#404] Operations documentation for migrating v2 dogus to v3

### Fixed
- [#408] Omit trailing CR/LF from upgrade script log lines to avoid visible line-ending escapes.
- [#408] Include stdout and stderr of Dogu V2 pre- and post-upgrade scripts in the operator logs, including output before a script failure.
- [#408] Exempt upgrade-script output from log sampling and finish active output writes before returning from a canceled exec.

## [v3.39.0] - 2026-11-11
### Fixed
- Clear the stopped status of a v3 dogu as soon as its HelmRelease is resumed, so that the dogu is reachable again after a restart.

## [v3.38.0] - 2026-11-10

### Changed
- [#387] updated exporter-sidecar to registry.cloudogu.com/k8s/rsync-sidecar:1.1.2

## [v3.37.0] - 2026-11-10
### Added
- [#391] Run the migration jobs of a v3 dogu chart during the migration from v2 and delete the v2 volume afterward
- [#359] Reject v3 dogu changes that shrink a volume or change its storage class (`Valid=False`).
- [#359] Enable V3 dogus to increase the volume size of their pvcs.
- [#359] Grow volumes of v3 dogus online by default; Helm value `offlineVolumeExpansion` enables the offline flow for storage that only expands unmounted volumes.

### Added
- [#393] Dev mode for v3 dogus: install a dogu from the dev chart in the annotation `k8s.cloudogu.com/dev-chart-url` instead of the dogu registry.
- [#388] Ensure dogu labels on all associated volumes of V3-Dogus

### Security
- [#397] Fix GO-CVEs: GO-2026-6865, GO-2026-6860, GO-2026-6866

## [v3.36.0] - 2026-11-06
### Removed
- [#374] Remove Dogu samples. Instead, use https://github.com/cloudogu/k8s-ecosystem-samples
- Remove the mock DCC for v3 dogus (`make mock-dcc-v3`). Use `make registry-staging` instead.

### Added
- Make targets `registry-staging`, `registry-prod` and `registry-env-status` to switch Harbor and the DCC v3 between staging and prod.
- [#360] Support stopping and starting v3 dogu workloads.
- [#358] Support `DoguRestart` for dogu v3.
- [#367] Warning condition and event when activating the export mode for V3 Dogus because is not implemented
- [#368] Detect whether a v3 dogu has to be migrated from v2 or installed
- [#354] The `HelmRelease` for a dogu is now suspended, if either Stop or PauseReconciliation is set for it, or a PVC resize has to be done.
    - The Condition UpdatePending is set to True, if any updates to OCI repositories are pending and reset, if there are no pending updates detected.
    - Most steps of the dogu reconciliation are skipped, if PauseReconciliation is set (except to set the Condition UpdatePending).
- [#377] Move the service account credentials of a v2 dogu into the migration secret `<dogu>-migration`
- [#381] create a migration pvc for dogu v2 to dogu v3 migration
- [#379] Cleanup Dogu v2 resources during migration to Dogu v3

### Changed
- [#383] Reduce logger noise on every reconcile
- Update go to 1.27.3
- [#387] Update the helmfile image's Go builder to 1.27.3.
- [#387] update to image cloudogu/dogu-additional-mounts-init:0.1.4

### Fixed
- [#372] Ignore updates of HelmReleases that only toggle the `Reconciling` condition, to avoid unnecessary reconciliations

## [v3.35.0] - 2026-10-20
### Added
- [#341] Experimental helmfile support

## [v3.34.0] - 2026-10-19
### Added
- [#365] Add new option to disable warp menu entries for v2 dogus
  - See `controllerManager.env.warpMenuDisabledV2Dogus` in `values.yaml`
### Changed
- [#362] Replace the logrus based logger with zap, which is the standard logging backend for operators built on controller-runtime.
  - The log output is now JSON by default. The new environment variable `LOG_FORMAT` switches between `json` and `text`.
  - `LOG_LEVEL` now defaults to `info` instead of `error`.
  - Log calls of the cesapp-lib and the k8s-apply-lib keep their log level instead of being logged as info.
  - The lifecycle logging of fx is logged in the same format as all other logs.
- [#362] Move the logging package to `internal/logging` and log via its `Info`, `Debug` and `Error` functions instead of `log.FromContext`.

## [v3.33.0] - 2026-10-15
### Added
- [#349] Add steps to dogu v3 deletion

## [v3.32.0] - 2026-10-12
### Added
- [#350] Map the flux `HelmRelease` status to dogu v3 conditions.
- [#350] Add a health controller that keeps the `Healthy` condition of dogu v3 in sync with its workloads.
- [#350] Set the conditions of dogu v3 to `Unknown` on operator shutdown.

## [v3.31.2] - 2026-10-12
### Fixed
- [#342] Exclude the export container for a Dogu from the security context update.
  - This prevents an infinite loop of pod termination and creation during export mode.

### Added
- [#353] Support runtime-patch-tpl.yaml to inject CES global configuration into Dogu v3 Helm values and update them on global configuration changes.
- [#339] Add step to validate values and template of a dogu helm chart
- [#339] Add mock for dcc v3

### Changed
- Update go to 1.27.2

### Security
- Fix GO-CVEs: GO-2026-6603, GO-2026-6610, GO-2026-6611, GO-2026-6612, GO-2026-6617

## [v3.31.1] - 2026-10-06
### Added
- [#340] Add a pre-flight checker for PVC expansions, shrink attempts, and storage class changes in rendered Dogu v3 charts.
- [#338] Add the creation of the flux `HelmRelease` resource for dogu v3 installation and upgrade.

## [v3.31.0] - 2026-10-01
### Added
- [#335] Download, verify and load Dogu v3 charts from Flux source-controller artifacts.

### Fixed
- [343] Add dogu v3 feature flag to avoid watching optional `flux.OCIRepository` resources.

## [v3.30.0] - 2026-09-22

**Attention:** This release is faulty and only works if the flux `OCIRepository` CRD is installed in the cluster.

### Added
- [#331] The creation of the flux `OCIRepository` resource for dogu v3 installation.

## [v3.29.1] - 2026-09-18
### Changed
- [#332] In-memory LRU cache for pulled dogu image configs to reduce the request burst on the container registry
  - Configurable via the `IMAGE_CONFIG_CACHE_SIZE` environment variable / `controllerManager.env.imageConfigCacheSize`
    Helm value (default `50`); set to `0` to disable caching
  - Relies on immutable image references

## [v3.29.0] - 2026-09-03
### Added
- [#326] Support the `v3beta1` Dogu CRD API version via a conversion webhook; `v2` remains the storage version for now to avoid unnecessary webhook calls during the migration period
  - Requires `cert-manager` to issue the webhook's TLS certificate; see `docs/development/v3beta1_conversion_webhook_en.md`
  - The operator only processes `v2` dogus for now; non-v2 dogus are safely skipped/rejected
- [#329] Add Dogu v3 handler stub
  - this allows for implementing the handling of API v3 dogus in a safe and v2-independent way

## [v3.28.0] - 2026-08-28
### Added
- [#325] Reloader for restarting workloads on ConfigMap and Secret changes
  - This feature is in preparation for DoguV3 and disabled by default.

## [v3.27.2] - 2026-08-20
### Fixed
- [#322] Prevent "resource name may not be empty" on dogu delete
- [#323] Requeue dogu deletions to be able to resolve SA dependency problems

## [v3.27.1] - 2026-07-31
### Added
- [#316] add German translations for releasing_crd
### Fixed
- [#320] Dogu post-upgrade scripts failed in some cases
  - Post-upgrade scripts should be called with both the old and the new version of the dogu as arguments.
    Because the new version was registered as current before calling the post-upgrade script, 
    the script got the new version in both arguments.

## [v3.27.0] - 2026-07-06
### Added
- [#313] Add WarpMenuEntry CR support for v2 dogus
  - Create and update `WarpMenuEntry` CRs derived from the local dogu descriptor for dogus carrying the `warp` tag
  - The feature can be enabled/disabled with `WARP_MENU_ENTRY_ENABLED` feature flag

## [v3.26.0] - 2026-06-05
### Fixed
- [#311] exposed port annotation mapping to use the dogu host port as `port` and container port as `targetPort`
- [#305] Fixed a restore issue where serviceaccounts of non-existing dogus caused the restore to fail.
- [#305] Update Makefiles to 10.7.2.

## [v3.25.0] - 2026-05-19
### Fixed
 - [#309] revert #302
   - do not write exposed ports to gateway configmap

## [v3.24.0] - 2026-05-07
### Added
- Add Exposition CR support for v2 dogus behind the `EXPOSITION_ENABLED` feature flag
  - Create and update `Exposition` CRs for routes and exposed ports of v2 dogus
  - Stop generating the legacy service annotations `k8s-dogu-operator.cloudogu.com/ces-services` and `k8s-dogu-operator.cloudogu.com/ces-exposed-ports` when Exposition is enabled

## [v3.23.0] - 2026-05-05
### Added
- [#302] expose ports for dogus

## [v3.22.0] - 2026-04-08
### Added 
- [#297] add timezone to dogus
  - added configmap value "timezone" to k8s-dogu-operator-manager-config
  - add environment variable TZ to all created dogu pods
  - add /etc/timezone to all created dogu pods

### Added
- [#285] Creating auth-registration CRs for v2-dogus when LOP-IdP is used
- [#285] Ignore auth-registration events when auth-registration is not enabled
- [#298] Feature flag to ignore postfix dependency for v2-dogus
  - This is to be used when postfix is installed as a component instead of a dogu.

### Fixed
- Make sure dogus can access new dogu version after upgrade; #298

## [v3.21.0] - 2026-03-19
### Removed
- [#291] Remove outdated ingress-nginx specific code and documentation 

## [v3.20.0] - 2026-03-19
### Added
- [#287] Add a volume mount for /etc/localtime to use the host system's timezone

## [v3.19.4] - 2026-03-06
### Changed
- [#283] Configure image pull for local development
  - The registry is not reachable with the local fqdn `k3ces.localdomain`

## [v3.19.3] - 2026-03-04
### Changed
- [#289] Allow version 3.x.x of k8s-ces-gateway
- [#289] Remove obsolete annotations in samples

## [v3.19.2] - 2026-02-17
### Security
- [#281] Fix Golang stdlib CVE-2025-68121

### Fixed
- Fixed error in Printf format string

## [v3.19.1] - 2026-01-28
### Changed
- [#279] Set controller reference for dogu PVCs after creation

## [v3.19.0] - 2026-01-07
### Changed
- [#276] do not check dependencies when dogu should be stopped

## [v3.18.0] - 2026-01-05
### Added
- [#274] Support for data volume storage class in Dogu-CR

## [v3.17.0] - 2025-12-11
### Fixed
- [#273] Recreate component service accounts if dogus are restored from a backup.

## [v3.16.0] - 2025-11-28
### Added
- [#271] Add v2 Dependency for k8s-ces-gateway `1.x.x || 2.x.x` to support new the version of k8s-ces-gateway.

## [v3.15.0] - 2025-10-28
### Added
- [#269] Functionality to create service accounts after their dependant is already installed
  - This is necessary as service accounts will be skipped if an optional dependency is not installed.
    If the dependency is installed later, this will ensure that the service account will be created.
  - This works by reconciling the dependent dogu.

### Changed
- [#265] Use `sh` instead of `bash` to support dogus which do not use our container base image with pre-installed bash.
  - This affects the startup probe which calls `doguctl` in a shell to check if the dogu is ready and
  - the support manager wich uses the shell to execute a sleep command while the dogu is in support mode.

### Fixed
- [#267] Fix networkpolicy enabled configuration and add missing rbac.

## [v3.14.0] - 2025-10-13
### Changed
- [#259] Continuously reconcile dogus
  - Refactor to step-based architecture
  - When necessary, automatically restart dogus to apply config changes
  - Do not depend on status for reconciliation
  - Set conditions for better alignment with k8s best practices
### Added
- [#259] Pause reconciliation for dogus with flag `spec.pauseReconciliation`

## [v3.13.0] - 2025-09-23
- [#262] Update Dependency to k8s-ces-gateway 1.x.x

## [v3.12.0] - 2025-09-12
### Changed
- [#260] Remove special treatment of nginx-dogu

### Added
- [#260] Dependency to k8s-ces-gateway 0.x.x

## [v3.11.2] - 2025-07-09
### Fixed
- [#253] Only update deployment for export mode when needed
- [#253] Sort capabilities in securityContext to prevent changes in the pod-template due to a different order of the capabilities

## [v3.11.1] - 2025-07-07
### Fixed
- [#148] Fix metadata file to use correct key

## [v3.11.0] - 2025-07-04
### Changed
- [#255] updated exporter-sidecar to registry.cloudogu.com/k8s/rsync-sidecar:1.1.0

### Added
- [#255] dogu-name as environment-variable for exporter-sidecar-container

### Fixed
- [#251] Use dogu name as default pod for command execution. 
  - enable service account creation while export mode is active

## [v3.10.0] - 2025-07-02
### Added
- [#148] Metadata Mapping for log level

## [v3.9.0] - 2025-06-25
### Added
- [#247] Implemented status field `dataVolumeSize` and the condition `meetsMinVolumeSize`. These fields will be updated on the operator start and every volume provisioning.

## [v3.8.2] - 2025-06-12
### Fixed
- [#248] Use correct user and group ids for the `additionalMounts` Init-Container.
  - Note that UIDs/GIDs need to be uniform for all dogu volumes, otherwise this feature may not work as expected
- [#248] update to image cloudogu/dogu-additional-mounts-init:0.1.2, so that user and group ids are set correctly.

## [v3.8.1] - 2025-06-12

- Release fehlgeschlagen

## [v3.8.0] - 2025-06-05
### Added
- [#240] Init-Container creation for `additionalMounts` from the Dogu-CRD.
  The dogu-operator now supports mounting configmaps or secrets in dogus with the `dogu-additional-mounts-init` container.
  - If only the `additionalMounts` change and there is no dogu upgrade, the dogu.json used for this process is fetched from the local dogu registry.
  - Thus, you can add a new volume while developing a dogu and test the `addtionalMounts`.
  - On dogu upgrades the routine will always use the new dogu descriptor from remote.

## [v3.7.0] - 2025-06-04
### Fixed
- [#245] Check Replica count instead of readiness status at Dogu startup to prevent blocking operator when a Dogu cannot be started

## [v3.6.0] - 2025-05-22
### Changed
- [#239] Extracted Dogu-CRD, Dogurestart-CRD and associated clients to own [repository](https://github.com/cloudogu/k8s-dogu-lib)
- [#242] Prevent decreasing volume size
- [#242] Update to dogu resource with new minimal volume size field

## [v3.5.1] - 2025-05-02
### Changed
- [#236] Set sensible resource requests and limits
- [#237] Set resource requests and limits in all containers of dogu, including init container

### Fixed
- A bug where the operator would not register the new dogu version on upgrade.

## [v3.5.0] - 2025-04-02
### Fixed
- [#210] A bug where the operator tried to create a service account for example CAS when it was not healthy.
This occurred in situations where the producer dogu got upgraded and immediately after that an installation with a service account create for that dogu happened.

## [v3.4.0] - 2025-03-31
### Added
- [#234] Add additional print columns and aliases to CRDs

## [v3.3.0] - 2025-03-24
## Added
- [#231] Export-Mode on Dogu-CR
  - This change adds an additional exporter-sidecar container to the pod of the dogu if the exportMode of a dogu is active

## Changed
- [#231] Update to go v1.24.1
- [#231] Update dogu operator CRD to 2.5.0

## [v3.2.1] - 2025-01-28
## Removed
- [#227] Remove allowPrivilegeEscalation flag

## [v3.2.0] - 2025-01-27
### Added
- [#225] Proxy support for the container and dogu registry. The proxy will be used from the secret `ces-proxy` which will be created by the setup or the blueprint controller.
- [#222] Functionality to set security-specific fields in Dogu descriptors and CRs.
  - These will be used to generate a security context for the deployment.

## [v3.1.1] - 2024-12-19
### Fixed 
- [#223] Removed unnecessary rbac proxy to fix CVE-2024-45337

## [v3.1.0] - 2024-12-16
### Added
- [#218] Missing RBACs for events
- [#216] Annotation for exposed ports

### Removed
- [#218] Leader-election. It is not necessary as we do not scale for now.
- [#216] Exposing services

### Fixed
- [#218] Problem with missing RBACs for events

## [v3.0.3] - 2024-12-12
### Added
- [#215] Create network policies for all dogus and their component-dependencies
- [#208] Disable default service-account auto-mounting for dogus
- [#208] Disable service-account token auto-mounting for exec-pods

## [v3.0.2] - 2024-12-05
### Added
- [#212] NetworkPolicy to deny all ingress traffic to this operator
 
### Changed
- [#204] fetch dogu descriptors with retry

### Added
- [#211] Create network policies for all dogus and their dogu-dependencies

## [v3.0.1] - 2024-10-29
### Fixed
- [#205] Use correct apiVersion `v1` in component patch template.

## [v3.0.0] - 2024-10-28
### Changed
- [#201] **Breaking**: The name of secret containing the container registry configurations changed from `k8s-dogu-operator-docker-registry` to `ces-container-registries`.
Use this secret and instead of mounting this as an environment variable the dogu-operator mount it as a file `/tmp/.docker/config.json`.
Add the environment variable `DOCKER_CONFIG` so that crane can use the configuration as default.

## [v2.3.0] - 2024-10-24
### Changed
- [#200] Restrict RBAC permissions as much as possible

## [v2.2.1] - 2024-10-18
### Changed
- [#198] Change go module to v2
- [#198] Change dogu api to v2
- [#198] Change mocks to be inpackage and testonly
- [#198] Change go version to 1.23.2
- [#198] Change makefile version to 9.3.1

## [v2.2.0] - 2024-09-25
### Changed
- [#196] Update k8s-registry-lib to v0.4.1

### Fixed
- [#192] Add missing clientSet-dependency to ManagerSet
    - This fixes a bug when removing component service-accounts
- [#190] Fix a bug where the dogu operator could not install dogus with optional dependencies because the old etcd not found error was used in dependency validation instead of the k8s not found error.

## [v2.1.0] - 2024-09-18
### Changed
- Relicense to AGPL-3.0-only

## [v2.0.1] - 2024-08-08
### Fixed
- [#187] Fix dependency for k8s-dogu-operator-crd in helm-chart
  - Now depends on `k8s-dogu-operator-crd:2.x.x-0` 

## [v2.0.0] - 2024-08-08
**Breaking Change ahead**
### Removed
- [#184] Remove support for internal ETCD

### Changed
- [#184] Add k8s-registry lib in version 0.2.2 to use config maps for configuration instead of the etcd.
  - This change requires all other installed dogus to use doguctl >= v0.12.1

## [v1.2.0] - 2024-06-12
### Added
- [#181] Handle dogu health states with a config map and provide dogus the volume mounts

### Changed
- [#182] Update dogu upgrade docs not to use doguctl state for handling upgrades

## [v1.1.0] - 2024-05-29
### Fixed
- [#171] Fix unnecessary creation of dogu PVCs.
- [#173] Fix start dogu-operator if dogu-cr is in cluster without a deployment

### Changed
- [#171] Only create PVCs for dogus with volumes that need backup.
- Update go version to 1.22
- Update go dependencies
- [#174] Use ConfigMaps in parallel to ETCD for the local dogu registry
- [#176] Add environment variable `ECOSYSTEM_MULTINODE` to identify if dogu is running in multinode.
- [#179] Use local dogu registry from k8s-registry-lib

## [v1.0.1] - 2024-03-22
### Fixed
- [#169] Fix dogu-operator-crd dependency version.

## [v1.0.0] - 2024-03-21

### Attention 
- This release is broken due to an invalid helm dependency version for the `dogu-operator-crd`

### Added
- [#149] Clarified escaping rules for running the operator locally
  (see [here](docs/development/development_guide_en.md) or [here](.env.template))
- [#151] Add field `stopped` in Dogu to start or stop the Dogu.
- [#151] Add new CRD `DoguRestart` to trigger a dogu restart.
  - The reconciler uses the `stopped` field from the Dogu.
- [#159] Manage Service Accounts provided by components
- [#162] Add start and shutdown handler to refresh the dogu health states.
- [#158] Add installed version to dogus status to be able to check the exact state of the dogu.

### Changed
- [#154] Only accept dogu volume sizes in binary format.
- [#156] Stabilized process when updating the status of the dogu cr.

### Fixed
- [#152] The health routine no longer marks a dogu as available if the deployment was scaled to 0.
- [#153] Fix dogu status of restart routine.
- [#167] Select dogu restart resources pro dogu for garbage collection.

## [v0.41.0] - 2024-01-23
### Changed
- Update go dependencies
- Particularly update the k8s-libraries to v0.29.1
- [#141] Improve documentation for running an offline Cloudogu EcoSystem.

## [v0.40.0] - 2024-01-03
### Added
- [#143] Track health on dogu CR

## [v0.39.2] - 2023-12-19
### Fixed
- [#145] Dogu startupProbe timeouts in airgapped environments
### Added
- [#145] Configurable startupProbe timeout

## [v0.39.1] - 2023-12-12
### Fixed
- [#139] Fix missing value for attribute `chownInitImage` in patch templates.

## [v0.39.0] - 2023-12-08
### Added
- [#137] Patch-template for mirroring this operator and its images
### Changed
- [#135] Replace monolithic K8s resource YAML into Helm templates
- Update Makefiles to 9.0.1

## [v0.38.0] - 2023-10-05
### Added
- [#133] Add CRD-Release to Jenkinsfile

### Changed
- [#130] updated go dependencies

### Fixed
- [#130] deprecation warning for argument `logtostderr` in kube-rbac-proxy

### Removed
- [#130] deprecated argument `logtostderr` from kube-rbac-proxy

## [v0.37.0] - 2023-09-15
### Changed
- [#128] Move component-dependencies to helm-annotations

### Removed
- this release cleans up unused code parts that are no longer required: no functionality has been changed

## [v0.36.0] - 2023-09-07
### Added
- [#118] Make implicitly used init container images explicit and configurable
   - this release adds a mandatory ConfigMap `k8s-dogu-operator-additional-images` which contains additionally used images
   - see the [operations docs](docs/operations/installing_operator_into_cluster_en.md) for more information
- [#125] Validate that `metadata.Name` equals simple dogu name in `spec.Name`.

### Fixed
- [#121] Operator cannot recognize multiple changes/required operations at once.
  - Now multiple required operations are detected and after the first operation is done, a requeue is triggered to execute the other ones.
- [#117] Fix waiting for PVC to be resized on "AzureDisk"-storage
  - The conditions "FileSystemResizePending" has to be checked for storage-interfaces (like "AzureDisk") that require a file system expansion before the additional space of an expanded volume is usable by pods.

## [v0.35.1] - 2023-08-31
### Added
- [#119] Add "k8s-etcd" as a dependency to the helm-chart

## [v0.35.0] - 2023-08-14
### Changed
- [#113] Prevent nginx HTTP 413 errors for too small body sizes in SCM-Manager and Jenkins in dogu resource samples
   - A default value of 1 GB per request is now in place
- Update versions for SCM-Manager (2.45.1-1) and Jenkins (2.401.3-1) in the sample dogu resources

### Fixed
- [#115] Fixes conflicts on status update during dogu installation 

## [v0.34.0] - 2023-07-07
### Added
- [#111] Add Helm chart release process to project

### Changed
- [#109] Dogu-volumes without backup (needsBackup: false) are now mounted to an emptyDir-volume.
  Dogu-volumes with backup (needsBackup: true) are mounted to the Dogu-PVC.

## [v0.33.0] - 2023-06-23
### Changed
- [#106] Resource limits (memory, cpu-cores, ephemeral storage) are now read from
  `/config/<dogu>/container_config/<resource-type>_limit` instead of `/config/<dogu>/pod_limit/<resource-type>`.
- [#106] Resource request are now handled separately from limits and can be configured through `/config/<dogu>/container_config/<resource-type>_request`.
- [#106] Defaults for these requests and limits can now be set in the `Configuration`-section of the `dogu.json`.
  These will be used if the key is not configured in the config registry.

### Fixed
- [#108] Failing execs on pods because of missing `VersionedParams`

## [v0.32.0] - 2023-06-21
### Changed
- [#104] Change the pre-upgrade process, so that it doesn't need to create the additional reserved volumes anymore. 
  To do so, we adapted the way of the k8s api (`kubectl cp`) and copied the script directly in the old container 
  by using `tar`. 

## [v0.31.0] - 2023-06-05
### Changed
- [#102] Generate only one loadbalancer service for all dogu exposed ports so that all will be available with the same
  ip. `Nginx ingress` needs additional information to route tcp and udp traffic. The dogu operator creates and updates
  configmaps (`tcp-services` and `udp-services`) for that.

## [v0.30.0] - 2023-05-12
### Added
- [#98] Support for service rewrite mechanism

### Removed
- [#100] Longhorn validation for PVCs

## [v0.29.2] - 2023-04-14
### Fixed
- [#96] Trim "dogus/" suffix only on URL "default" schema
  - this change avoids removing the endpoint suffix for the "index" schema

## [v0.29.1] - 2023-04-11
### Fixed
- [#93] Delete additional ingress annotations if not present on the dogu resource
- [#94] Correct ingress annotation in docs and sample

## [v0.29.0] - 2023-04-06
### Added
- [#91] Add additional ingress annotations to dogu resource. Append those annotations to the dogu's service.

## [v0.28.0] - 2023-04-04
### Changed
- [#89] Add retry mechanism when pulling image metadata to avoid installation/upgrade interrupts if errors occur.  
Moreover, increase the backoff time to 10 minutes when waiting for an exec pod to pull the dogu image.

## [v0.27.0] - 2023-03-27
### Added
- [#87] Support for Split-DNS environments

## [v0.26.1] - 2023-03-03
### Fixed
- [#85] Fix DoS vulnerability by upgrading the k8s controller-runtime (along with `k8s-apply-lib`)

## [v0.26.0] - 2023-02-23
### Added
- The dogu operator can now handle existing private dogu keys.
### Changed
- [#83] Stabilize the dogu registration process.
  - Dogus only will be enabled last in the registration process to prevent faulty states in error cases.
### Fixed
- [#79] Fix a bug where an installation failed if old PVCs stuck with terminating status.

## [v0.25.0] - 2023-02-17
### Added
- [#81] Add optional volume mounts for selfsigned certs of the docker and dogu registries.

## [v0.24.0] - 2023-02-08
### Added
- [#78] Add a no spam filter to process every event thrown by the controller.
### Fixed
- [#76] Fix an issue where an update of a deployment in the dogu upgrade process lead to a resource conflict.

## [v0.23.0] - 2023-02-06
### Added
- [#74] Add init container for dogus with volumes to execute chown on the directories with the specified uid and gid.

## [v0.22.0] - 2023-01-31
### Changed
- [#72] Remove the service environment variables from dogu pods with `enableServiceLinks: false` in the podspec of
  the dogu pods. Cluster-aware dogus are generally discouraged to use service link env vars because of security considerations. Instead, the service DNS names should be used to address these services as described in the [Kubernetes documentation](https://kubernetes.io/docs/concepts/services-networking/service/#dns).
- Update makefiles to version 7.2.0.
- Update ces-build-lib to 1.62.0.

## [v0.21.0] - 2023-01-11
### Changed
- [#70] add/update label for consistent mass deletion of CES K8s resources
  - select any k8s-dogu-operator related resources like this: `kubectl get deploy,pod,dogu,rolebinding,... -l app=ces,app.kubernetes.io/name=k8s-dogu-operator`
  - select all CES components like this: `kubectl get deploy,pod,dogu,rolebinding,... -l app=ces`

## [v0.20.0] - 2023-01-06
### Added
- Added kubernetes client for handling dogu resources of a cluster.
### Fixed
- Accept kind `ces` for ces control service accounts.

## [v0.19.0] - 2022-12-22
### Added
- [#44] Support for expanding dogu volumes. For details see [volume expansion docs](docs/operations/expand_volume_en.md).

## [v0.18.1] - 2022-12-20
### Fixed
- [#66] Fixes dogu upgrade problems of `official/scm` dogus and add a fallback strategy to execute pre-upgrade scripts
  - for a detailed discussion please see the [dogu upgrade docs](docs/operations/dogu_upgrades_en.md).
- Fixes a nil pointer panic when upgrading Dogus without `state` health check

## [v0.18.0] - 2022-12-01
### Added
- [#61] Add the yaml of the Dogu CRD in api package. Other controllers/operators can consume it for e.g. integration
  tests with envtest. The `generate` make target will refresh the yaml.

## [v0.17.0] - 2022-11-24
### Fixed
- [#62] Fix wrong exposed service object key. During the creation of exposed services some wrong object keys are used. 
  Later-on this leads to an error when tried to get these resources.
- [#64] Fix the creation of service annotations by ignoring all irrelevant environment variables and by correctly
  splitting environment variables containing multiple `=`.

## [v0.16.0] - 2022-11-18
### Added
- [#59] Support for extended volume definitions in the `dogu.json`, allowing the creation of kubernetes specific 
  volumes.
- [#59] Support for extended service account definitions in the `dogu.json`, allowing the creation of kubernetes 
  accounts for dogus.

### Removed
- [#59] Mechanism to patch the generated dogu deployment with custom volumes and service account names. These are now
  supported by the `dogu.json` and natively generated into the deployment.

## [v0.15.0] - 2022-11-15
### Changed
- [#55] Refactoring the creation and update of kubernetes dogu resources.
- Extract interfaces and mocks to an internal package, which removes duplicate interfaces and avoids import cycles.

## [v0.14.0] - 2022-11-09
### Added
- [#48] Make dogu registry URL schema configurable.
- [#47] Execute Dogu pre-upgrade scripts in upgrade process. See [dogu upgrades](docs/operations/dogu_upgrades_en.md).
- [#51] Execute Dogu post-upgrade scripts in upgrade process. See [dogu upgrades](docs/operations/dogu_upgrades_en.md).

### Removed
- [#52] Remove cesapp dependency and use cesapp-lib.

## [v0.13.0] - 2022-10-12
### Added
- [#43] Dogu resource has now a support mode, which leads the dogu pods to a freeze but running state.
  This is useful in cases where the dogu is in a restart loop. See [support mode](docs/operations/dogu_support_mode_en.md)
  for more information.

## [v0.12.0] - 2022-09-29
### Added
- [#41] Fire events to the specific dogu resource when installing or deleting a dogu. See 
[event policy](docs/development/event_policy_for_the_operator_en.md) for more information.
- [#40] Support dogu upgrades
  - `k8s-dogu-operator` checks the dogu health and all its dependencies similar to the `cesapp`
  - The current PVC handling ignores any changes for dogu upgrades. This issue will be solved later.
  - for more information about requeueing and internal error handling [the docs on reconciliation](docs/development/reconciliation_en.md)
    provide more insights

### Fixed
- fixes a possible parsing error when the environment variable `LOG_LEVEL` is set but empty

### Changed
- [#41] Update makefiles to version `v7.0.1`.

## [v0.11.0] - 2022-08-29
### Changed
- [#36] Update `cesapp-lib` to version `v0.4.0`
- [#36] Update `k8s-apply-lib` to version `v0.4.0`
- [#36] Changed the loggers for the both libs `cesapp-lib` and `k8s-apply-lib` according to the new logging interface.

## [v0.10.0] - 2022-08-25
### Changed
- [#38] Detect existing PVC when installing a dogu. This allows users to store initial data for dogus before their 
installation. See [documentation](docs/operations/edit_dogu_volume_data_en.md) for more details.
- [#38] Update `ces-build-lib` to version 1.56.0
- [#38] Update `makefiles` to version 6.3.0

## [v0.9.1] - 2022-07-18
### Fixed
- [#34] Fixed a permission issue where the remote registry trys to write to a non-privileged cache dir.

## [v0.9.0] - 2022-07-13
### Added
- [#28] Dogu hardware limit updater responsible to update the deployments of dogus with configured container limits.

### Changed
- [#28] Updated cesapp-lib to version 0.2.0
- [#29] Remove implementation of the remote http dogu registry and instead, reuse the implementation from the cesapp-lib.
- [#31] Split dogu manager in separate components according to it functions (install, update, delete).

## [v0.8.0] - 2022-06-08
### Added
- [#26] Allow the definition of custom Deployment in dogus. In such custom Deployments it is possible
  to define extra volumes,volume mounts, and the used service account for the dogu Deployment.

## [v0.7.0] - 2022-06-07
### Added
- [#6] Installing generic kubernetes resources when installing a dogu. These resources need to be provided by the dogu 
image at the `k8s` folder in the root path (`/k8s`):
  - There are no restriction for namespaced resources.
  - The creation of cluster scoped resources is restricted and also their 
  deletion is not performed automatically as they could be used inside multiple namespaces. 

### Changed
- [#6] Update makefiles to version 6.0.2

## [v0.6.0] - 2022-05-24
### Added
- [#19] Remove service account on dogu deletion.

## [v0.5.0] - 2022-05-23
### Added
- [#20] Detect and write encrypted configuration entries for dogus into the etcd registry when installing a dogu.

## [v0.4.0] - 2022-05-12
### Added
- [#15] Add startup probe based on state at dogu deployment generation
- [#15] Add liveness probe based on tcp port at dogu deployment generation

## [v0.3.1] - 2022-05-12
### Fixed
- [#17] Requeue dogu installation when an error occurs when creating a dependent service account.

## [v0.3.0] - 2022-05-03
### Added
- [#2] Annotation `k8s-dogu-operator.cloudogu.com/ces-services` to Dogu-`Services` containing information of
  related CES services. For more information see [Annotations](/docs/operations/annotations_en.md).
- [#13] The automatic generation of service accounts

### Changed
- [#11] **Breaking Change ahead!** The secret containing the dogu registry data was split and renamed from 
  `dogu-registry-com` to `k8s-dogu-operator-dogu-registry` and `k8s-dogu-operator-docker-registry`.
  It also received the registry endpoint as an additional literal besides username and password. Existing user
  need to delete their old secret and create two new ones. The creation process is described 
  [here](docs/operations/configuring_the_container_registry_en.md) and
  [here](docs/operations/configuring_the_dogu_registry_en.md).
- [#2] Update makefiles to version 5.0.0

## [v0.2.0] - 2022-04-01
### Added
- [#8] Add the opportunity to process custom dogu descriptors with configmaps
- [#8] Use status field of the dogu resource to identify its state
- [#4] Add functionality to remove dogus
- [#4] Restrict the dogu-operator with rbac resources to operate only in the configured namespace

### Changed
- [#8] Ignore incoming dogu resources if their specs did not change
    - this is likely to happen after status updates where the old and new dogu specs do not differ

## [v0.1.0] - 2022-03-18
### Added
- [#1] initial release
