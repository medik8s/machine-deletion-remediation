package v1alpha1

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

//+kubebuilder:webhook:path=/validate-machine-deletion-remediation-medik8s-io-v1alpha1-machinedeletionremediation,mutating=false,failurePolicy=fail,sideEffects=None,groups=machine-deletion-remediation.medik8s.io,resources=machinedeletionremediations,verbs=create;update,versions=v1alpha1,name=vmachinedeletionremediation.kb.io,admissionReviewVersions=v1

var mdrWebhookLog = logf.Log.WithName("machinedeletionremediation-webhook")

// MachineDeletionRemediationValidator validates MachineDeletionRemediation
// CRs at admission time, enforcing the trusted-namespace boundary.
type MachineDeletionRemediationValidator struct{}

var _ admission.Validator[*MachineDeletionRemediation] = &MachineDeletionRemediationValidator{}

// SetupMDRWebhookWithManager registers the webhook with the manager.
func SetupMDRWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, &MachineDeletionRemediation{}).
		WithValidator(&MachineDeletionRemediationValidator{}).
		Complete()
}

// ValidateCreate rejects MachineDeletionRemediation creates outside trusted namespaces.
func (v *MachineDeletionRemediationValidator) ValidateCreate(_ context.Context, mdr *MachineDeletionRemediation) (admission.Warnings, error) {
	mdrWebhookLog.Info("validate create", "name", mdr.Name, "namespace", mdr.Namespace)
	if err := ValidateTrustedNamespace("MachineDeletionRemediation", mdr.Name, mdr.Namespace); err != nil {
		mdrWebhookLog.Info("Admission denied", "operation", "CREATE", "name", mdr.Name, "namespace", mdr.Namespace, "reason", err.Error())
		return nil, err
	}
	return nil, nil
}

// ValidateUpdate rejects MachineDeletionRemediation updates outside trusted namespaces.
func (v *MachineDeletionRemediationValidator) ValidateUpdate(_ context.Context, _ *MachineDeletionRemediation, newMdr *MachineDeletionRemediation) (admission.Warnings, error) {
	mdrWebhookLog.Info("validate update", "name", newMdr.Name, "namespace", newMdr.Namespace)
	if err := ValidateTrustedNamespace("MachineDeletionRemediation", newMdr.Name, newMdr.Namespace); err != nil {
		mdrWebhookLog.Info("Admission denied", "operation", "UPDATE", "name", newMdr.Name, "namespace", newMdr.Namespace, "reason", err.Error())
		return nil, err
	}
	return nil, nil
}

// ValidateDelete is a no-op: deleting a CR is always allowed.
func (v *MachineDeletionRemediationValidator) ValidateDelete(_ context.Context, _ *MachineDeletionRemediation) (admission.Warnings, error) {
	return nil, nil
}
