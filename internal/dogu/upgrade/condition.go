package upgrade

// ConditionUpgradeValid tells whether the requested version change of a dogu is allowed.
// It is owned by the upgrade validation alone, so it never competes with the chart validation for ConditionValid.
//
// TODO: move to k8s-dogu-lib next to the other condition types of the dogu.
const ConditionUpgradeValid = "UpgradeValid"
