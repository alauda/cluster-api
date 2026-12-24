package runtime

import (
	"strings"
	"testing"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
)

func TestRenderFetchScriptIsFailClosedAndSelfCleaning(t *testing.T) {
	file, command, err := RenderFetchScript(FetchSpec{
		SecretName: "apiserver-certs-abc",
		SecretUID:  "secret-uid",
		Files:      []cpv1alpha1.ManagedFileSpec{{Key: "client-ca.crt", Path: "/etc/kubernetes/pki/acp/client-ca.crt", SHA256: strings.Repeat("a", 64), Mode: "0644"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if file.Path != FetchScriptPath || file.Permissions != "0700" || !strings.HasPrefix(file.Content, "#!/bin/bash\nset -euo pipefail\n") {
		t.Fatalf("unexpected script file: %#v", file)
	}
	for _, want := range []string{
		"trap 'rm -f -- /run/acp-bootstrap/fetch.kubeconfig' EXIT",
		"install -d -m 0700 /etc/kubernetes/pki/acp",
		"metadata.uid",
		"sha256sum -c",
		"chmod 0644",
		"mv -f --",
	} {
		if !strings.Contains(file.Content, want) {
			t.Fatalf("script does not contain %q:\n%s", want, file.Content)
		}
	}
	if command != "/bin/bash /run/acp-bootstrap/fetch-materials.sh || exit 1" {
		t.Fatalf("unexpected command %q", command)
	}
}

func TestRenderFetchScriptRejectsUnsafeMaterialPath(t *testing.T) {
	_, _, err := RenderFetchScript(FetchSpec{
		SecretName: "apiserver-certs-abc",
		SecretUID:  "secret-uid",
		Files:      []cpv1alpha1.ManagedFileSpec{{Key: "bad", Path: "/etc/kubernetes/pki/../admin.conf", SHA256: strings.Repeat("a", 64), Mode: "0600"}},
	})
	if err == nil {
		t.Fatal("expected unsafe path to be rejected")
	}
}

func TestValidateDriftRejectsMismatchedEpoch(t *testing.T) {
	binding := LockBinding{OperationID: "op", Epoch: 4, RevisionName: "rev", RevisionUID: "uid", RevisionHash: strings.Repeat("a", 64), MaterialUID: "material"}
	op := coord.ActiveOperation{OperationID: "op", Epoch: 3, TargetRevision: "rev", RevisionUID: "uid", RevisionHash: strings.Repeat("a", 64), MaterialUID: "material"}
	if err := ValidateLockBinding(binding, &op, nil, nil); err == nil {
		t.Fatal("expected epoch drift to be rejected")
	}
}

func TestNoMaterialReferenceSkipsInjection(t *testing.T) {
	injected, err := BuildMaterialInjection(nil, nil, "machine")
	if err != nil {
		t.Fatal(err)
	}
	if injected != nil {
		t.Fatalf("expected no injection without material reference: %#v", injected)
	}
}

func TestRenderDefaultManagedArgsUsesReleaseLineDefaults(t *testing.T) {
	args, err := RenderDefaultManagedArgs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 2 || args[0].Name != "tls-min-version" || args[0].Value != "VersionTLS12" || args[1].Name != "tls-cipher-suites" {
		t.Fatalf("unexpected defaults: %#v", args)
	}
}

var _ = bootstrapv1.File{}
