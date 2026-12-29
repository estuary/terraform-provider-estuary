package graphql

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

func TestDiscoverCapture(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{
		DiscoverStatus: "SUCCESS",
		Discovered: []estuarytest.DraftSpec{
			{CatalogName: "acmeCo/source", CatalogType: captureType, Model: json.RawMessage(`{"bindings":[{"resource":{"table":"orders","limit":5},"target":"acmeCo/orders"}]}`)},
			{CatalogName: "acmeCo/orders", CatalogType: collectionType, Model: json.RawMessage(`{"key":["/id"]}`)},
		},
	}

	resources, err := startClient(test, estuary).DiscoverCapture(context.Background(), "acmeCo/source", "", catalog.RawCapture{"bindings": []any{}})

	if err != nil {
		test.Fatal(err)
	}

	if want := map[string]map[string]any{"acmeCo/orders": {"table": "orders", "limit": 5}}; !reflect.DeepEqual(resources, want) {
		test.Errorf("resources = %v, want %v", resources, want)
	}

	if dataPlane, sent := estuary.Variables["CreateDiscover"]["dataPlane"]; !sent || dataPlane != nil {
		test.Errorf("data plane = %v, want null so Estuary chooses it", dataPlane)
	}

	estuary.AssertOperations(test, "CreateDraft", "StageDraftSpecs", "CreateDiscover", "Discover", "DraftSpecs", "DraftSpecs", "DeleteDraft")
}

func TestFailedDiscoveriesDiscardTheDraft(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{DiscoverStatus: "DISCOVER_FAILED", DraftErrors: []estuarytest.DraftError{{CatalogName: "acmeCo/source", Detail: "connection refused"}}}

	_, err := startClient(test, estuary).DiscoverCapture(context.Background(), "acmeCo/source", "", catalog.RawCapture{"bindings": []any{}})

	if err == nil || !strings.Contains(err.Error(), "DISCOVER_FAILED\n- acmeCo/source: connection refused") {
		test.Errorf("error = %v, want the discovery error", err)
	}

	estuary.AssertOperations(test, "CreateDraft", "StageDraftSpecs", "CreateDiscover", "Discover", "DeleteDraft")
}

func TestDraftCollectionsCopyWithoutThePublicationID(test *testing.T) {
	var collections draftCollections = draftCollections{
		"acmeCo/users": {CatalogName: "acmeCo/users", CatalogType: new(collectionType), Model: json.RawMessage(`{"key":["/id"]}`), ExpectPubID: "0011"},
	}

	collections.Copy("acmeCo/users", "acmeCo/members")
	collections.Remove("acmeCo/users")

	if copied := collections["acmeCo/members"]; copied.CatalogName != "acmeCo/members" || copied.ExpectPubID != "" || string(copied.Model) != `{"key":["/id"]}` || collections.Defined("acmeCo/users") {
		test.Errorf("collections = %v, want only acmeCo/members, without a publication ID", collections)
	}
}
