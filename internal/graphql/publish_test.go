package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mongodb"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

// publishDekaf publishes a materialization without bindings to estuary.
func publishDekaf(test *testing.T, estuary *estuarytest.Estuary) error {
	test.Helper()

	return startClient(test, estuary).PublishMaterialization(context.Background(), "acmeCo/dekaf", "", catalog.RawMaterialization{"bindings": []any{}})
}

func TestPublishMaterialization(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{PublicationStatus: []string{"queued", "success"}, EncryptionReply: `{"password_sops":"ENC[x]","address":"db","sops":{}}`}
	var spec catalog.RawMaterialization = catalog.RawMaterialization{
		"endpoint":    map[string]any{"connector": map[string]any{"image": "example/materialize:v1", "config": map[string]any{"address": "db", "password": "hunter2"}}},
		"bindings":    []any{},
		"expectPubId": catalog.NewEntryPubID,
	}

	if err := startClient(test, estuary).PublishMaterialization(context.Background(), "acmeCo/materialize", estuarytest.DataPlane, spec); err != nil {
		test.Fatal(err)
	}

	estuary.AssertOperations(test, "ConnectorSpec", "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "Publication")
	estuary.AssertStaged(test, estuarytest.DraftSpec{
		CatalogName: "acmeCo/materialize",
		CatalogType: materializationType,
		Model:       json.RawMessage(`{"bindings":[],"endpoint":{"connector":{"config":{"address":"db","password_sops":"ENC[x]","sops":{}},"image":"example/materialize:v1"}}}`),
		ExpectPubID: catalog.NewEntryPubID,
	})

	if variables := estuary.Variables["CreatePublication"]; variables["dryRun"] != false || variables["dataPlane"] != estuarytest.DataPlane || variables["draftId"] != "draft-1" {
		test.Errorf("publication variables = %v, want the draft published on the data plane", variables)
	}

	if len(estuary.Encrypted) != 1 || estuary.Encrypted[0] != `{"config":{"address":"db","password":"hunter2"},"schema":{"type":"object"}}` {
		test.Errorf("encryption requests = %v, want the config and its schema", estuary.Encrypted)
	}
}

func TestPublishSkipsUnchangedSpecs(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{Live: map[string]estuarytest.LiveSpec{
		"acmeCo/dekaf": {CatalogType: materializationType, LastPubID: "0011", Model: json.RawMessage(`{"endpoint":{"dekaf":{"variant":"tinybird","config":{"token_sops":"ENC[x]","sops":{"mac":"y"}}}},"bindings":[]}`)},
	}}
	var spec catalog.RawMaterialization = catalog.RawMaterialization{
		"bindings":    []any{},
		"endpoint":    map[string]any{"dekaf": map[string]any{"variant": "tinybird", "config": map[string]any{"token_sops": "ENC[x]", "sops": map[string]any{"mac": "y"}}}},
		"expectPubId": "0011",
	}

	if err := startClient(test, estuary).PublishMaterialization(context.Background(), "acmeCo/dekaf", "", spec); err != nil {
		test.Fatal(err)
	}

	estuary.AssertOperations(test, "LiveSpecs", "LiveSpecs")
}

func TestFailedPublicationsDiscardTheDraft(test *testing.T) {
	expectations := map[string]struct {
		status   string
		detail   string
		conflict bool
	}{
		"build failure":        {"buildFailed", "password hunter2 was refused", false},
		"conflict status":      {"expectPubIdMismatch", "the spec changed", true},
		"conflict description": {"buildFailed", "This spec was updated (expected publication ID 0011, actual 0022)", true},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{PublicationStatus: []string{expected.status}, DraftErrors: []estuarytest.DraftError{{CatalogName: "acmeCo/dekaf", Detail: expected.detail}}}
		var ctx context.Context = catalog.WithSecrets(context.Background(), "hunter2")

		err := startClient(test, estuary).PublishMaterialization(ctx, "acmeCo/dekaf", "", catalog.RawMaterialization{"bindings": []any{}})

		if err == nil || errors.Is(err, catalog.ErrPublicationConflict) != expected.conflict {
			test.Fatalf("%s: error = %v, want conflict %t", name, err, expected.conflict)
		}

		if want := expected.status + "\n- acmeCo/dekaf: " + strings.ReplaceAll(expected.detail, "hunter2", "***"); !strings.HasSuffix(err.Error(), want) {
			test.Errorf("%s: error = %q, want it to end with %q", name, err, want)
		}

		estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "DeleteDraft")
	}
}

func TestLockFailuresNameTheSpec(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{PublicationStatus: []string{"buildIdLockFailure"}, LockFailures: []string{"acmeCo/orders"}}

	var err error = publishDekaf(test, estuary)

	if err == nil || !strings.HasSuffix(err.Error(), "buildIdLockFailure\n- acmeCo/orders: "+lockFailureDetail) || errors.Is(err, catalog.ErrPublicationConflict) {
		test.Errorf("error = %v, want the changed spec named, and no conflict on the published one", err)
	}
}

func TestPublicationsSurviveOutages(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationOutages: map[string]int{"Publication": 2}}

	if err := publishDekaf(test, estuary); err != nil {
		test.Fatal(err)
	}

	estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "Publication", "Publication")
}

func TestOutagesRepeatOnlyIdempotentOperations(test *testing.T) {
	expectations := map[string]struct {
		outages    map[string]int
		failed     bool
		operations []string
	}{
		"idempotent":     {map[string]int{"LiveSpecs": 1, "StageDraftSpecs": 1}, false, []string{"LiveSpecs", "LiveSpecs", "CreateDraft", "StageDraftSpecs", "StageDraftSpecs", "CreatePublication", "Publication"}},
		"not idempotent": {map[string]int{"CreatePublication": 1}, true, []string{"LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "DeleteDraft"}},
	}

	for name, expected := range expectations {
		test.Run(name, func(test *testing.T) {
			var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationOutages: expected.outages}

			var err error = publishDekaf(test, estuary)

			if (err != nil) != expected.failed {
				test.Errorf("error = %v, want a failure = %t", err, expected.failed)
			}

			estuary.AssertOperations(test, expected.operations...)
		})
	}
}

func TestDeniedStatusReadsFailAtOnce(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationErrors: map[string]string{"Publication": "access denied"}}

	if err := publishDekaf(test, estuary); err == nil || !strings.Contains(err.Error(), "access denied (FORBIDDEN)") {
		test.Errorf("error = %v, want the denial", err)
	}

	estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "DeleteDraft")
}

func TestPermanentStatusFailuresStopThePolling(test *testing.T) {
	expectations := map[string]string{
		"rejected query":     `{"data":null,"errors":[{"message":"Unknown field \"lockFailures\"","locations":[{"line":6,"column":7}]}]}`,
		"undecodable reply":  "<html>",
		"reply without data": "{}",
	}

	for name, body := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationReplies: map[string]estuarytest.Reply{"Publication": {Status: http.StatusOK, Body: body}}}

		if err := publishDekaf(test, estuary); err == nil || !strings.Contains(err.Error(), "may still finish") {
			test.Errorf("%s: error = %v, want it to tell the publication may still finish", name, err)
		}

		estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication", "DeleteDraft")
	}
}

func TestUncertainPublicationsAreReported(test *testing.T) {
	expectations := map[string]struct {
		reply     estuarytest.Reply
		uncertain bool
	}{
		"gateway timeout":   {estuarytest.Reply{Status: http.StatusGatewayTimeout}, true},
		"undecodable reply": {estuarytest.Reply{Status: http.StatusOK, Body: "<html>"}, true},
		"unauthorized":      {estuarytest.Reply{Status: http.StatusUnauthorized}, false},
		"failed operation":  {estuarytest.Reply{Status: http.StatusOK, Body: `{"errors":[{"message":"draft not found","path":["createPublication"]}]}`}, false},
		"rejected query":    {estuarytest.Reply{Status: http.StatusOK, Body: `{"errors":[{"message":"Unknown argument"}]}`}, false},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationReplies: map[string]estuarytest.Reply{"CreatePublication": expected.reply}}

		if err := publishDekaf(test, estuary); err == nil || strings.Contains(err.Error(), "may still finish") != expected.uncertain {
			test.Errorf("%s: error = %v, want it uncertain = %t", name, err, expected.uncertain)
		}

		estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "DeleteDraft")
	}
}

func TestInterruptedPublicationsDiscardTheDraft(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{PublicationStatus: []string{"queued"}}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)

	defer cancel()

	if err := startClient(test, estuary).PublishMaterialization(ctx, "acmeCo/dekaf", "", catalog.RawMaterialization{"bindings": []any{}}); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may still finish") {
		test.Errorf("error = %v, want the deadline and that the publication may still finish", err)
	}

	if last := estuary.Operations[len(estuary.Operations)-1]; last != "DeleteDraft" {
		test.Errorf("last operation = %s, want the draft deleted", last)
	}
}

func TestStagingFailuresDiscardTheDraft(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{OperationErrors: map[string]string{"StageDraftSpecs": "invalid model"}}

	if err := publishDekaf(test, estuary); err == nil {
		test.Error("publishing an invalid model didn't fail")
	}

	estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "DeleteDraft")
}

func TestPublishCaptureResetsLiveCollections(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{
		PublicationStatus: []string{"success"},
		Live:              map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: collectionType, LastPubID: "0011", Model: json.RawMessage(`{"key":["/id"]}`)}},
	}
	var client *Client = startClient(test, estuary)

	if err := client.PublishCapture(context.Background(), "acmeCo/source", "", catalog.RawCapture{"bindings": []any{}}, []string{"acmeCo/orders"}, nil); err != nil {
		test.Fatal(err)
	}

	estuary.AssertStaged(test,
		estuarytest.DraftSpec{CatalogName: "acmeCo/source", CatalogType: captureType, Model: json.RawMessage(`{"bindings":[]}`)},
		estuarytest.DraftSpec{CatalogName: "acmeCo/orders", CatalogType: collectionType, Model: json.RawMessage(`{"key":["/id"],"reset":true}`)},
	)

	if err := client.PublishCapture(context.Background(), "acmeCo/source", "", catalog.RawCapture{"bindings": []any{}}, []string{"acmeCo/missing"}, nil); err == nil || !strings.Contains(err.Error(), "acmeCo/missing") {
		test.Errorf("error = %v, want the missing collection named", err)
	}
}

func TestPublishCaptureDiscoversMissingCollections(test *testing.T) {
	var users map[string]any = map[string]any{"resource": map[string]any{"database": "shop", "collection": "users"}, "target": "acmeCo/shop/users"}
	var orders map[string]any = map[string]any{"resource": map[string]any{"database": "shop", "collection": "orders"}, "target": "acmeCo/shop/orders"}
	var published []string = []string{"LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication"}
	var discovered []string = []string{"CreateDraft", "StageDraftSpecs", "CreateDiscover", "Discover", "DraftSpecs", "DraftSpecs", "DeleteDraft"}

	expectations := map[string]struct {
		discovery  catalog.Discovery
		operations []string
		staged     string
		wantError  string
	}{
		"nothing missing": {
			discovery:  catalog.Discovery{Collections: []string{"acmeCo/shop/orders"}},
			operations: append([]string{"LiveSpecs"}, published...),
			staged:     "acmeCo/source",
		},
		"missing collection": {
			discovery:  catalog.Discovery{Collections: []string{"acmeCo/shop/orders", "acmeCo/shop/users"}},
			operations: append(append([]string{"LiveSpecs"}, discovered...), published...),
			staged:     "acmeCo/source acmeCo/source acmeCo/shop/users",
		},
		"undiscovered collection": {
			discovery:  catalog.Discovery{Collections: []string{"acmeCo/shop/missing"}},
			operations: append([]string{"LiveSpecs"}, discovered...),
			staged:     "acmeCo/source",
			wantError:  "discovery found no resource for the bindings targeting acmeCo/shop/missing",
		},
		"all bindings": {
			discovery:  catalog.Discovery{AllBindings: true},
			operations: append(append([]string{}, discovered...), published...),
			staged:     "acmeCo/source acmeCo/source acmeCo/shop/users",
		},
	}

	for name, expected := range expectations {
		var names []string
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{
			PublicationStatus: []string{"success"},
			DiscoverStatus:    "SUCCESS",
			Live: map[string]estuarytest.LiveSpec{
				"acmeCo/source":      {CatalogType: captureType, LastPubID: "0011"},
				"acmeCo/shop/orders": {CatalogType: collectionType, Model: json.RawMessage(`{"key":["/_id"],"schema":{}}`)},
			},
			Discovered: []estuarytest.DraftSpec{
				{CatalogName: "acmeCo/shop/orders", CatalogType: collectionType, Model: json.RawMessage(`{"schema":{},"key":["/_id"]}`)},
				{CatalogName: "acmeCo/shop/users", CatalogType: collectionType, Model: json.RawMessage(`{"schema":{},"key":["/_id"]}`)},
				{CatalogName: "acmeCo/source", CatalogType: captureType, Model: json.RawMessage(`{"bindings":[{"resource":{"_meta":{"path":["shop","users"]},"database":"shop","collection":"users"},"target":"acmeCo/shop/users"},{"resource":{"database":"shop","collection":"orders"},"target":"acmeCo/shop/orders"}]}`)},
			},
		}

		expected.discovery.Identifier = mongodb.Spec{}

		err := startClient(test, estuary).PublishCapture(context.Background(), "acmeCo/source", estuarytest.DataPlane, catalog.RawCapture{"bindings": []any{users, orders}, "expectPubId": "0011"}, nil, &expected.discovery)

		if expected.wantError == "" && err != nil || expected.wantError != "" && (err == nil || !strings.Contains(err.Error(), expected.wantError)) {
			test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
		}

		estuary.AssertOperations(test, expected.operations...)

		for _, spec := range estuary.Staged {
			names = append(names, spec.CatalogName)

			if spec.CatalogName == "acmeCo/source" && spec.ExpectPubID != "0011" {
				test.Errorf("%s: capture staged with publication ID %q, want 0011", name, spec.ExpectPubID)
			}
		}

		if strings.Join(names, " ") != expected.staged {
			test.Errorf("%s: staged = %v, want %s", name, names, expected.staged)
		}

		if len(estuary.Staged) < 2 {
			continue
		}

		if string(estuary.Staged[0].Model) != `{"bindings":[]}` {
			test.Errorf("%s: discovered capture = %s, want it without bindings", name, estuary.Staged[0].Model)
		}

		if !strings.Contains(string(estuary.Staged[1].Model), `"path":["shop","users"]`) {
			test.Errorf("%s: published capture = %s, want the discovered metadata", name, estuary.Staged[1].Model)
		}

		if estuary.Variables["CreateDiscover"]["dataPlane"] != estuarytest.DataPlane {
			test.Errorf("%s: discovery variables = %v, want the data plane", name, estuary.Variables["CreateDiscover"])
		}
	}
}

func TestDeleteCatalogEntry(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{
		PublicationStatus: []string{"success"},
		Live:              map[string]estuarytest.LiveSpec{"acmeCo/source": {CatalogType: captureType, LastPubID: "0011", Model: json.RawMessage(`{"bindings":[]}`)}},
	}
	var client *Client = startClient(test, estuary)

	if err := client.DeleteCatalogEntry(context.Background(), "acmeCo/source"); err != nil {
		test.Fatal(err)
	}

	estuary.AssertOperations(test, "LiveSpecs", "CreateDraft", "StageDraftSpecs", "CreatePublication", "Publication")

	if specs, _ := json.Marshal(estuary.Variables["StageDraftSpecs"]["specs"]); string(specs) != `[{"catalogName":"acmeCo/source","catalogType":null,"expectPubId":"0011","model":null}]` {
		test.Errorf("staged = %s, want a deletion of the live entry with explicit nulls", specs)
	}

	if err := client.DeleteCatalogEntry(context.Background(), "acmeCo/missing"); err == nil {
		test.Error("deleting a missing entry didn't fail")
	}
}
