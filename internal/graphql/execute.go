package graphql

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

//go:embed operations/*.graphql
var operationFiles embed.FS

// operation is a GraphQL operation, defined in the operations file of its name.
type operation struct {
	name       string
	idempotent bool
}

type operationRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

type operationError struct {
	Message    string `json:"message"`
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

type operationResponse[Data any] struct {
	Data   *Data            `json:"data"`
	Errors []operationError `json:"errors"`
}

type pageInfo struct {
	HasNextPage bool    `json:"hasNextPage"`
	EndCursor   *string `json:"endCursor"`
}

// createdJob is what the mutations creating a draft, a publication or a discover return.
type createdJob struct {
	ID string `json:"id"`
}

var (
	liveSpecsOperation         operation = operation{name: "LiveSpecs", idempotent: true}
	connectorSpecOperation     operation = operation{name: "ConnectorSpec", idempotent: true}
	createDraftOperation       operation = operation{name: "CreateDraft"}
	stageDraftSpecsOperation   operation = operation{name: "StageDraftSpecs", idempotent: true}
	draftSpecsOperation        operation = operation{name: "DraftSpecs", idempotent: true}
	deleteDraftOperation       operation = operation{name: "DeleteDraft", idempotent: true}
	createPublicationOperation operation = operation{name: "CreatePublication"}
	publicationOperation       operation = operation{name: "Publication", idempotent: true}
	createDiscoverOperation    operation = operation{name: "CreateDiscover"}
	discoverOperation          operation = operation{name: "Discover", idempotent: true}
)

const (
	apiPath            string = "/api/graphql"
	operationDirectory string = "operations/"
	operationExtension string = ".graphql"
)

// execute runs operation with variables and returns its data, failing on any GraphQL error.
func execute[Data any](ctx context.Context, client *Client, operation operation, variables map[string]any) (Data, error) {
	var data Data
	var received operationResponse[Data]

	query, err := operationFiles.ReadFile(operationDirectory + operation.name + operationExtension)

	if err != nil {
		return data, fmt.Errorf("reading the operation %s: %w", operation.name, err)
	}

	tflog.Debug(ctx, "Executing GraphQL operation", map[string]any{"operation": operation.name})

	responseBody, err := client.api.Post(ctx, httpclient.Request{
		Path: apiPath,
		Body: operationRequest{
			Query:         string(query),
			OperationName: operation.name,
			Variables:     variables,
		},
		Idempotent: operation.idempotent,
	})

	if err != nil {
		return data, fmt.Errorf("%s: %w", operation.name, client.withResponseBody(ctx, err))
	}

	if err := json.Unmarshal(responseBody, &received); err != nil {
		return data, fmt.Errorf("%s: decoding the response: %w", operation.name, err)
	}

	if len(received.Errors) > 0 {
		return data, fmt.Errorf("%s: %s", operation.name, client.masked(ctx, joinErrors(received.Errors)))
	}

	if received.Data == nil {
		return data, fmt.Errorf("%s: the response has no data", operation.name)
	}

	return *received.Data, nil
}

// paginate calls readPage with the cursor of each page until the last one.
func paginate(readPage func(cursor *string) (pageInfo, error)) error {
	var cursor *string

	for {
		page, err := readPage(cursor)

		if err != nil || !page.HasNextPage {
			return err
		}

		if page.EndCursor == nil {
			return errors.New("the page has no end cursor")
		}

		cursor = page.EndCursor
	}
}

func joinErrors(operationErrors []operationError) string {
	var messages []string

	for _, operationError := range operationErrors {
		var message string = operationError.Message

		if operationError.Extensions.Code != "" {
			message += " (" + operationError.Extensions.Code + ")"
		}

		messages = append(messages, message)
	}

	return strings.Join(messages, "; ")
}

// withResponseBody adds the masked response body to an HTTP status error.
func (client *Client) withResponseBody(ctx context.Context, err error) error {
	var statusError *httpclient.StatusError

	if !errors.As(err, &statusError) || len(statusError.Body) == 0 {
		return err
	}

	return fmt.Errorf("%w: %s", err, truncated(client.masked(ctx, string(statusError.Body)), client.options.QuotedBodyLimit))
}

// truncated returns text cut to limit bytes.
func truncated(text string, limit int) string {
	if len(text) <= limit {
		return text
	}

	return strings.ToValidUTF8(text[:limit], "") + "..."
}

// optional returns the variable of an optional argument, null when empty.
func optional(argument string) any {
	if argument == "" {
		return nil
	}

	return argument
}
