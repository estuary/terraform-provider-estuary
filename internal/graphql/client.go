package graphql

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/estuary/terraform-provider-estuary/internal/commons/masking"
)

// Client is the catalog backend calling the control-plane GraphQL API.
type Client struct {
	api        *httpclient.Client
	encryption *httpclient.Client
	options    Options
}

var _ catalog.Backend = (*Client)(nil)

// commandContext returns ctx bounded by timeout and masking the token and ctx secrets in logs.
func (client *Client) commandContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, _ = masking.Context(ctx, client.options.APIToken)

	return context.WithTimeout(ctx, timeout)
}

// masked returns text without the token and the ctx secrets.
func (client *Client) masked(ctx context.Context, text string) string {
	return masking.Text(text, masking.ContextPatterns(ctx, client.options.APIToken))
}

// NewClient returns a Client configured by options, see DefaultOptions. Catalog names include the tenant.
func NewClient(options Options) (*Client, error) {
	if err := options.validate(); err != nil {
		return nil, err
	}

	api, err := httpclient.NewClient(options.APIURL, http.Header{"Authorization": {"Bearer " + options.APIToken}}, options.HTTPPolicy)

	if err != nil {
		return nil, fmt.Errorf("creating the API client: %w", err)
	}

	encryption, err := httpclient.NewClient(options.EncryptionURL, nil, options.HTTPPolicy)

	if err != nil {
		return nil, fmt.Errorf("creating the config encryption client: %w", err)
	}

	return &Client{
		api:        api,
		encryption: encryption,
		options:    options,
	}, nil
}
