package graphql

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
)

func TestSpecBatches(test *testing.T) {
	var small draftSpec = draftSpec{Model: json.RawMessage(`{}`)}
	var large draftSpec = draftSpec{Model: make(json.RawMessage, 11)}
	var many []draftSpec

	for range 4 {
		many = append(many, small)
	}

	expectations := map[string]struct {
		specs []draftSpec
		sizes []int
	}{
		"none":         {nil, nil},
		"by count":     {many, []int{3, 1}},
		"by size":      {[]draftSpec{small, large, small}, []int{1, 1, 1}},
		"single large": {[]draftSpec{large}, []int{1}},
	}

	for name, expected := range expectations {
		var batches [][]draftSpec = specBatches(expected.specs, 3, 10)

		if len(batches) != len(expected.sizes) {
			test.Fatalf("%s: %d batches, want %d", name, len(batches), len(expected.sizes))
		}

		for index, size := range expected.sizes {
			if len(batches[index]) != size {
				test.Errorf("%s: batch %d has %d specs, want %d", name, index, len(batches[index]), size)
			}
		}
	}
}

func TestDraftedDocument(test *testing.T) {
	var drafted string = captureType
	var other string = collectionType

	expectations := map[string]struct {
		specs     []draftSpec
		wantError string
	}{
		"drafted":      {[]draftSpec{{CatalogName: "acmeCo/source", CatalogType: &drafted, Model: json.RawMessage(`{"bindings":[]}`)}}, ""},
		"no specs":     {nil, "the draft has no capture acmeCo/source"},
		"another name": {[]draftSpec{{CatalogName: "acmeCo/other", CatalogType: &drafted, Model: json.RawMessage(`{}`)}}, "the draft has no capture acmeCo/source"},
		"another type": {[]draftSpec{{CatalogName: "acmeCo/source", CatalogType: &other, Model: json.RawMessage(`{}`)}}, "the draft has no capture acmeCo/source"},
		"no model":     {[]draftSpec{{CatalogName: "acmeCo/source", CatalogType: &drafted, Model: json.RawMessage(`null`)}}, "is empty"},
	}

	for name, expected := range expectations {
		document, err := draftedDocument(expected.specs, "acmeCo/source", captureType)

		if expected.wantError == "" && (err != nil || document == nil) {
			test.Errorf("%s: document = %v, error = %v", name, document, err)
		}

		if expected.wantError != "" && (err == nil || !strings.Contains(err.Error(), expected.wantError)) {
			test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
		}
	}
}

func TestDraftDeletionsAreRetried(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{}
	var refused atomic.Bool

	estuary.Serve(test)

	var server *httptest.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, received *http.Request) {
		if refused.CompareAndSwap(false, true) {
			writer.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		estuary.ServeHTTP(writer, received)
	}))

	defer server.Close()

	client, err := NewClient(FakeOptions(server.URL))

	if err != nil {
		test.Fatal(err)
	}

	client.discardDraft(context.Background(), "draft-1")

	estuary.AssertOperations(test, "DeleteDraft")
}
