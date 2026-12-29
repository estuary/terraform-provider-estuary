package provider

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/flowctl"
	"github.com/estuary/terraform-provider-estuary/internal/graphql"
)

// Backends the provider can reach Estuary through.
const (
	flowctlBackend string = "flowctl"
	graphqlBackend string = "graphql"
	defaultBackend string = flowctlBackend
)

// supportedBackends are the values the backend setting accepts.
var supportedBackends []string = []string{flowctlBackend, graphqlBackend}

type backendOptions struct {
	flowctlPath string
	token       string
}

// newFlowctlBackend returns the backend running the flowctl binary, failing when it isn't installed.
func newFlowctlBackend(options backendOptions) (catalog.Backend, error) {
	flowctlResolvedPath, err := exec.LookPath(options.flowctlPath)

	if err != nil {
		return nil, fmt.Errorf("flowctl binary %q not found. Install flowctl, set flowctl_path in the provider to its location, "+
			"or set backend to %q, which doesn't need it: %w", options.flowctlPath, graphqlBackend, err)
	}

	return flowctl.NewClient(flowctlResolvedPath, options.token), nil
}

// newBackend returns the catalog backend registered under name.
func newBackend(backendName string, options backendOptions) (catalog.Backend, error) {
	switch backendName {
	case flowctlBackend:
		return newFlowctlBackend(options)
	case graphqlBackend:
		return graphql.NewClient(graphql.DefaultOptions(options.token))
	default:
		return nil, fmt.Errorf("catalog backend %q isn't supported. The supported backends are %s", backendName, strings.Join(supportedBackends, " and "))
	}
}
