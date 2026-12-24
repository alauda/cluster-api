package runtime

import (
	"fmt"
	"strings"

	"code.alauda.io/acp/library/acp-platform-lib/pkg/apiserver"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
)

func RenderDefaultManagedArgs(spec *configv1.APIServerSpec) ([]cpv1alpha1.ManagedArg, error) {
	rt, err := apiserver.ResolveRuntime(spec, apiserver.RuntimeInput{})
	if err != nil {
		return nil, err
	}
	args := make([]cpv1alpha1.ManagedArg, 0, len(rt.Flags()))
	for _, flag := range rt.Flags() {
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
