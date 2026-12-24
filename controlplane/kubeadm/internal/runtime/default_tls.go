package runtime

import (
	"fmt"
	"strings"

	"code.alauda.io/acp/library/acp-platform-lib/pkg/apiserver"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
)

// RenderDefaultManagedArgs renders the release-line default TLS policy without reading or watching the workload cluster.
func RenderDefaultManagedArgs(spec *configv1.APIServerSpec) ([]cpv1alpha1.ManagedArg, error) {
	rt, err := apiserver.ResolveRuntime(spec, apiserver.RuntimeInput{})
	if err != nil {
		return nil, err
	}
	flags := rt.Flags()
	args := make([]cpv1alpha1.ManagedArg, 0, len(flags))
	for _, flag := range flags {
		nameValue, ok := strings.CutPrefix(flag, "--")
		if !ok {
			return nil, fmt.Errorf("default managed flag %q does not start with --", flag)
		}
		name, value, ok := strings.Cut(nameValue, "=")
		if !ok || name == "" || value == "" {
			return nil, fmt.Errorf("default managed flag %q is not name=value", flag)
		}
		args = append(args, cpv1alpha1.ManagedArg{Name: name, Value: value})
	}
	return args, nil
}
