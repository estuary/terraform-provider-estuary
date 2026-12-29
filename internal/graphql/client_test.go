package graphql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

// FakeOptions returns the options of a Client polling the in-memory Estuary at serverURL.
func FakeOptions(serverURL string) Options {
	var options Options = DefaultOptions(estuarytest.Token)

	options.APIURL = serverURL
	options.EncryptionURL = serverURL
	options.PollInterval = 10 * time.Millisecond
	options.HTTPPolicy.BackoffStart = 10 * time.Millisecond

	return options
}

// startClient serves estuary for the duration of the test and returns a Client of it.
func startClient(test *testing.T, estuary *estuarytest.Estuary) *Client {
	test.Helper()

	client, err := NewClient(FakeOptions(estuary.Serve(test)))

	if err != nil {
		test.Fatal(err)
	}

	return client
}

func TestGraphqlErrorsFailMasked(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationErrors: map[string]string{"LiveSpecs": "hunter2 and " + estuarytest.Token + " can't read acmeCo/orders"}}
	var ctx context.Context = catalog.WithSecrets(context.Background(), "hunter2")

	_, err := startClient(test, estuary).ReadSpec(ctx, "acmeCo/orders")

	if err == nil || !strings.Contains(err.Error(), "LiveSpecs: *** and *** can't read acmeCo/orders (FORBIDDEN)") {
		test.Errorf("error = %v, want the masked GraphQL error", err)
	}
}

func TestHTTPErrorsQuoteTheMaskedBody(test *testing.T) {
	var server *httptest.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "invalid token "+estuarytest.Token, http.StatusUnauthorized)
	}))

	defer server.Close()

	client, err := NewClient(FakeOptions(server.URL))

	if err != nil {
		test.Fatal(err)
	}

	if _, err := client.ReadDataPlane(context.Background(), "acmeCo/orders"); err == nil || !strings.Contains(err.Error(), "status 401 Unauthorized: invalid token ***") {
		test.Errorf("error = %v, want the status and its masked body", err)
	}
}

func TestNewClientValidatesItsOptions(test *testing.T) {
	var withoutPolling Options = DefaultOptions(estuarytest.Token)
	var withoutBatches Options = DefaultOptions(estuarytest.Token)
	var withoutOutages Options = DefaultOptions(estuarytest.Token)
	var withoutPolicy Options = DefaultOptions(estuarytest.Token)

	withoutPolling.PollInterval = 0
	withoutBatches.SpecsPerBatch = 0
	withoutOutages.OutageTimeout = 0
	withoutPolicy.HTTPPolicy = httpclient.Policy{}

	expectations := map[string]struct {
		options  Options
		accepted bool
	}{
		"defaults":        {DefaultOptions(estuarytest.Token), true},
		"without token":   {DefaultOptions(""), false},
		"without polling": {withoutPolling, false},
		"without batches": {withoutBatches, false},
		"without outages": {withoutOutages, false},
		"without policy":  {withoutPolicy, false},
	}

	for name, expected := range expectations {
		if _, err := NewClient(expected.options); (err == nil) != expected.accepted {
			test.Errorf("%s: error = %v, want accepted = %t", name, err, expected.accepted)
		}
	}
}
