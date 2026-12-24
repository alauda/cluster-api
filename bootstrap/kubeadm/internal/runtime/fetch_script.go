package runtime

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	controlplane "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	validation "k8s.io/apimachinery/pkg/util/validation"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
)

const (
	FetchScriptPath     = "/run/acp-bootstrap/fetch-materials.sh"
	FetchKubeconfigPath = "/run/acp-bootstrap/fetch.kubeconfig"
	FetchCommand        = "/bin/bash /run/acp-bootstrap/fetch-materials.sh || exit 1"
)

type FetchSpec struct {
	SecretName string
	SecretUID  string
	Files      []cpv1alpha1.ManagedFileSpec
}

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// RenderFetchScript produces a standalone fail-closed script and a single local command.
// Keeping failure handling local prevents a customer-provided cloud-init command from inheriting
// a controller-owned shell option while still making kubeadm join impossible after a fetch error.
func RenderFetchScript(spec FetchSpec) (bootstrapv1.File, string, error) {
	if errs := validation.IsDNS1123Subdomain(spec.SecretName); len(errs) > 0 {
		return bootstrapv1.File{}, "", fmt.Errorf("invalid material Secret name %q: %s", spec.SecretName, strings.Join(errs, "; "))
	}
	if spec.SecretUID == "" {
		return bootstrapv1.File{}, "", fmt.Errorf("material Secret UID must not be empty")
	}
	if len(spec.Files) == 0 {
		return bootstrapv1.File{}, "", fmt.Errorf("at least one material file is required")
	}
	files := append([]cpv1alpha1.ManagedFileSpec(nil), spec.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	seen := map[string]struct{}{}
	var body strings.Builder
	body.WriteString("#!/bin/bash\nset -euo pipefail\numask 077\n")
	body.WriteString("KUBECONFIG_PATH=" + shellQuote(FetchKubeconfigPath) + "\n")
	body.WriteString("trap 'rm -f -- /run/acp-bootstrap/fetch.kubeconfig' EXIT\n")
	body.WriteString("MATERIAL_JSON=$(kubectl --kubeconfig=\"$KUBECONFIG_PATH\" get secret " + shellQuote(spec.SecretName) + " -n kube-system -o json)\n")
	body.WriteString("test \"$(jq -er '.metadata.uid' <<<\"$MATERIAL_JSON\")\" = " + shellQuote(spec.SecretUID) + "\n")
	body.WriteString("install -d -m 0700 /etc/kubernetes/pki/acp\n")
	for _, file := range files {
		if err := controlplane.ValidateManagedPath(file.Path); err != nil {
			return bootstrapv1.File{}, "", err
		}
		if _, ok := seen[file.Path]; ok {
			return bootstrapv1.File{}, "", fmt.Errorf("duplicate material path %q", file.Path)
		}
		seen[file.Path] = struct{}{}
		if file.Key == "" || file.Mode == "" || !sha256Pattern.MatchString(file.SHA256) || (file.Mode != "0600" && file.Mode != "0644") {
			return bootstrapv1.File{}, "", fmt.Errorf("invalid material file %q", file.Path)
		}
		body.WriteString("tmp=$(mktemp " + shellQuote(file.Path+".tmp.XXXXXX") + ")\n")
		body.WriteString("jq -er --arg key " + shellQuote(file.Key) + " '.data[$key]' <<<\"$MATERIAL_JSON\" | base64 --decode > \"$tmp\"\n")
		body.WriteString("printf '%s  %s\\n' " + shellQuote(file.SHA256) + " \"$tmp\" | sha256sum -c -\n")
		body.WriteString("chmod " + file.Mode + " \"$tmp\"\n")
		body.WriteString("mv -f -- \"$tmp\" " + shellQuote(file.Path) + "\n")
	}
	return bootstrapv1.File{Path: FetchScriptPath, Owner: "root:root", Permissions: "0700", Content: body.String()}, FetchCommand, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
