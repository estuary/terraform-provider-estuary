package graphql_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
	"github.com/estuary/terraform-provider-estuary/internal/graphql"
	"github.com/estuary/terraform-provider-estuary/internal/provider"
	frameworkprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

// Environment of the test binary when it stands in for another program.
const (
	roleVariable    string = "ESTUARY_TEST_ROLE"
	urlVariable     string = "ESTUARY_TEST_URL"
	backendVariable string = "ESTUARY_BACKEND"
)

const (
	flowctlRole     string = "flowctl"
	providerRole    string = "provider"
	flowctlBackend  string = "flowctl"
	graphqlBackend  string = "graphql"
	providerAddress string = "registry.terraform.io/estuary/estuary"
	raceSettings    string = "GORACE=atexit_sleep_ms=0"
)

// redirectedProvider is the Estuary provider whose GraphQL backend, when selected, reaches the fake Estuary.
type redirectedProvider struct {
	frameworkprovider.Provider
}

func (redirectedProvider redirectedProvider) Configure(ctx context.Context, configureReq frameworkprovider.ConfigureRequest, configureResp *frameworkprovider.ConfigureResponse) {
	redirectedProvider.Provider.Configure(ctx, configureReq, configureResp)

	if configureResp.Diagnostics.HasError() {
		return
	}

	var session *catalog.Session = configureResp.ResourceData.(*catalog.Session)

	if _, isGraphql := session.Backend.(*graphql.Client); !isGraphql {
		return
	}

	client, err := graphql.NewClient(graphql.FakeOptions(os.Getenv(urlVariable)))

	if err != nil {
		configureResp.Diagnostics.AddError("Creating the GraphQL backend", err.Error())

		return
	}

	session.Backend = client
}

func serveProvider() error {
	return providerserver.Serve(context.Background(), func() frameworkprovider.Provider {
		return redirectedProvider{provider.New("test")()}
	}, providerserver.ServeOpts{Address: providerAddress})
}

// runFlowctl runs the command line in the fake Estuary, which reads and writes the same files.
func runFlowctl() error {
	command, err := json.Marshal(estuarytest.FlowctlCommand{Arguments: os.Args[1:], Home: os.Getenv("HOME")})

	if err != nil {
		return err
	}

	reply, err := http.Post(os.Getenv(urlVariable)+estuarytest.FlowctlPath, "application/json", bytes.NewReader(command))

	if err != nil {
		return err
	}

	defer func() { _ = reply.Body.Close() }()

	output, err := io.ReadAll(reply.Body)

	if err == nil && reply.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s", output)
	}

	if err == nil {
		_, err = os.Stdout.Write(output)
	}

	return err
}

func TestMain(suite *testing.M) {
	var err error

	switch os.Getenv(roleVariable) {
	case flowctlRole:
		err = runFlowctl()
	case providerRole:
		err = serveProvider()
	default:
		os.Exit(suite.Run())
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// installProgram writes an executable named name running the test binary as role, and returns its path. RaceSettings
// spares each run the second the race detector waits at exit.
func installProgram(test *testing.T, name string, role string, serverURL string) string {
	test.Helper()

	var program string = filepath.Join(test.TempDir(), name)

	binary, err := os.Executable()

	if err != nil {
		test.Fatal(err)
	}

	var script string = fmt.Sprintf("#!/bin/sh\n%s %s=%q %s=%q exec %q \"$@\"\n", raceSettings, roleVariable, role, urlVariable, serverURL, binary)

	if err := os.WriteFile(program, []byte(script), 0700); err != nil {
		test.Fatal(err)
	}

	return program
}
