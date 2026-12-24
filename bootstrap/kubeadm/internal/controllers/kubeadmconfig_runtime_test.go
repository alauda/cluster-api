package controllers

import (
	"testing"

	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
	runtimelib "sigs.k8s.io/cluster-api/bootstrap/kubeadm/internal/runtime"
)

func TestInitBootstrapPhaseValidation(t *testing.T) {
	config := &bootstrapv1.KubeadmConfig{}
	if phase, err := runtimelib.InitBindingPhase(config); err != nil || phase != "" {
		t.Fatalf("empty legacy phase: phase=%q err=%v", phase, err)
	}
	config.Annotations = map[string]string{runtimelib.AnnBootstrapPhase: "InitUnadopted"}
	if phase, err := runtimelib.InitBindingPhase(config); err != nil || phase != "InitUnadopted" {
		t.Fatalf("init phase: phase=%q err=%v", phase, err)
	}
	config.Annotations[runtimelib.AnnBootstrapPhase] = "AdoptedManaged"
	if _, err := runtimelib.InitBindingPhase(config); err == nil {
		t.Fatal("managed phase must not be consumed by init path")
	}
}
