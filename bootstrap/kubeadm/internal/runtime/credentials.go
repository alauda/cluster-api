package runtime

import (
	"context"
	"encoding/base64"
	"fmt"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	bootstrapv1 "sigs.k8s.io/cluster-api/api/bootstrap/kubeadm/v1beta2"
)

const (
	DefaultMaterialTokenTTL = time.Hour
	MaterialTokenAudience   = "acp.alauda.io/control-plane-material-fetch"
	MaterialFetchNamespace  = "kube-system"
)

type CredentialManager struct {
	Client       client.Client
	Namespace    string
	TokenTTL     time.Duration
	APIServerURL string
	ClusterCA    []byte
	RoleName     string
}

type IssuedCredential struct {
	ServiceAccountName string
	RoleBindingName    string
	Token              string
	Kubeconfig         bootstrapv1.File
}

// Issue creates only the per-machine identity needed to read one immutable material Secret.
func (m *CredentialManager) Issue(ctx context.Context, machineName string, materialRef *cpv1alpha1.MaterialSecretRef) (*IssuedCredential, error) {
	if materialRef == nil {
		return nil, nil
	}
	if m == nil || m.Client == nil {
		return nil, fmt.Errorf("credential manager client must not be nil")
	}
	if m.Namespace == "" {
		m.Namespace = MaterialFetchNamespace
	}
	if m.TokenTTL <= 0 {
		m.TokenTTL = DefaultMaterialTokenTTL
	}
	if m.APIServerURL == "" || m.RoleName == "" {
		return nil, fmt.Errorf("API server URL and per-revision Role name are required")
	}
	name := bootstrapIdentityName(machineName)
	if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
		return nil, fmt.Errorf("invalid bootstrap identity %q: %v", name, errs)
	}
	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: m.Namespace, Name: name}}
	if err := m.Client.Create(ctx, sa); err != nil {
		return nil, fmt.Errorf("create material fetch ServiceAccount: %w", err)
	}
	rb := &rbacv1.RoleBinding{
		ObjectMeta: metav1.ObjectMeta{Namespace: m.Namespace, Name: name},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: m.RoleName},
		Subjects:   []rbacv1.Subject{{Kind: "ServiceAccount", Name: name, Namespace: m.Namespace}},
	}
	if err := m.Client.Create(ctx, rb); err != nil {
		_ = m.Client.Delete(ctx, sa)
		return nil, fmt.Errorf("create material fetch RoleBinding: %w", err)
	}
	seconds := int64(m.TokenTTL / time.Second)
	if seconds < 1 {
		return nil, fmt.Errorf("token TTL must be at least one second")
	}
	tokenRequest := &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{Audiences: []string{MaterialTokenAudience}, ExpirationSeconds: &seconds}}
	if err := m.Client.SubResource("token").Create(ctx, sa, tokenRequest); err != nil {
		_ = m.Client.Delete(ctx, rb)
		_ = m.Client.Delete(ctx, sa)
		return nil, fmt.Errorf("request material fetch token: %w", err)
	}
	if tokenRequest.Status.Token == "" {
		_ = m.Client.Delete(ctx, rb)
		_ = m.Client.Delete(ctx, sa)
		return nil, fmt.Errorf("TokenRequest returned an empty token")
	}
	kubeconfig := renderFetchKubeconfig(m.APIServerURL, m.ClusterCA, tokenRequest.Status.Token)
	return &IssuedCredential{ServiceAccountName: name, RoleBindingName: name, Token: tokenRequest.Status.Token, Kubeconfig: kubeconfig}, nil
}

func (m *CredentialManager) Delete(ctx context.Context, machineName string) error {
	if m == nil || m.Client == nil {
		return fmt.Errorf("credential manager client must not be nil")
	}
	name := bootstrapIdentityName(machineName)
	var errs []error
	for _, obj := range []client.Object{
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Namespace: m.NamespaceOrDefault(), Name: name}},
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: m.NamespaceOrDefault(), Name: name}},
	} {
		if err := m.Client.Delete(ctx, obj); err != nil && client.IgnoreNotFound(err) != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("delete material fetch identity: %v", errs)
	}
	return nil
}

func (m *CredentialManager) NamespaceOrDefault() string {
	if m != nil && m.Namespace != "" {
		return m.Namespace
	}
	return MaterialFetchNamespace
}

func bootstrapIdentityName(machineName string) string {
	name := "acp-cp-fetch-" + machineName
	if len(name) <= 63 {
		return name
	}
	return name[:63]
}

func renderFetchKubeconfig(server string, ca []byte, token string) bootstrapv1.File {
	content := fmt.Sprintf("apiVersion: v1\nkind: Config\nclusters:\n- name: workload\n  cluster:\n    server: %s\n    certificate-authority-data: %s\nusers:\n- name: fetcher\n  user:\n    token: %s\ncontexts:\n- name: fetch\n  context:\n    cluster: workload\n    user: fetcher\ncurrent-context: fetch\n", server, base64.StdEncoding.EncodeToString(ca), token)
	// The kubeconfig is rendered locally and is deleted by fetch-materials.sh on every exit path.
	return bootstrapv1.File{Path: FetchKubeconfigPath, Owner: "root:root", Permissions: "0600", Content: content}
}
