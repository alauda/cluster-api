package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
		"rm -f -- /run/acp-bootstrap/fetch.kubeconfig",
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

func TestRenderFetchScriptBashSyntaxAndMockKubectl(t *testing.T) {
	data := []byte("material")
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	file, _, err := RenderFetchScript(FetchSpec{SecretName: "apiserver-certs-abc", SecretUID: "secret-uid", Files: []cpv1alpha1.ManagedFileSpec{{Key: "client-ca.crt", Path: "/etc/kubernetes/pki/acp/client-ca.crt", SHA256: sha, Mode: "0644"}}})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	script := strings.ReplaceAll(file.Content, "/run/acp-bootstrap", root)
	script = strings.ReplaceAll(script, "/etc/kubernetes/pki/acp", filepath.Join(root, "pki"))
	scriptPath := filepath.Join(root, "fetch-materials.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("bash", "-n", scriptPath).Run(); err != nil {
		t.Fatalf("bash -n: %v", err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	mock := "#!/bin/bash\ncase \"$*\" in *metadata.uid*) printf secret-uid ;; *) printf bWF0ZXJpYWw= ;; esac\n"
	mockPath := filepath.Join(bin, "kubectl")
	if err := os.WriteFile(mockPath, []byte(mock), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", scriptPath)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mock fetch failed: %v\n%s", err, output)
	}
	installed, err := os.ReadFile(filepath.Join(root, "pki", "client-ca.crt"))
	if err != nil || string(installed) != string(data) {
		t.Fatalf("installed material = %q, err=%v", installed, err)
	}
	badMock := "#!/bin/bash\ncase \"$*\" in *metadata.uid*) printf wrong-uid ;; *) printf bWF0ZXJpYWw= ;; esac\n"
	if err := os.WriteFile(mockPath, []byte(badMock), 0700); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("bash", scriptPath).Run(); err == nil {
		t.Fatal("UID mismatch must fail closed")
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

func TestValidateDriftBaselineAndMismatchedEpoch(t *testing.T) {
	binding := LockBinding{OperationID: "op", Epoch: 4, RevisionName: "rev", RevisionUID: "uid", RevisionHash: strings.Repeat("a", 64), MaterialUID: "material", ClusterUID: "cluster", OwnerKind: coord.OwnerGlobalKCP, Phase: coord.PhaseBootstrap}
	op := coord.ActiveOperation{OperationID: "op", Epoch: 4, TargetRevision: "rev", RevisionUID: "uid", RevisionHash: strings.Repeat("a", 64), MaterialUID: "material", ClusterUID: "cluster", OwnerKind: coord.OwnerGlobalKCP, Phase: coord.PhaseBootstrap}
	revision := &cpv1alpha1.ControlPlaneRevision{ObjectMeta: metav1.ObjectMeta{Name: "rev", UID: "uid"}, Spec: cpv1alpha1.ControlPlaneRevisionSpec{Digest: cpv1alpha1.RevisionDigest{Hash: strings.Repeat("a", 64)}, APIServer: cpv1alpha1.APIServerRevisionSpec{MaterialRef: &cpv1alpha1.MaterialSecretRef{Name: "material", UID: "material"}}}}
	if err := ValidateLockBinding(binding, &op, revision, nil); err != nil {
		t.Fatalf("valid baseline rejected: %v", err)
	}
	op.Epoch = 3
	if err := ValidateLockBinding(binding, &op, revision, nil); err == nil || !strings.Contains(err.Error(), "epoch") {
		t.Fatalf("expected epoch drift, got %v", err)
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
