package graphql

import (
	"errors"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
)

// Options configures a Client. ConnectorTimeout bounds the operations that run a connector, CommandTimeout the
// others, and OutageTimeout how long the status of a running job may stay unreadable.
type Options struct {
	APIURL           string
	EncryptionURL    string
	APIToken         string
	HTTPPolicy       httpclient.Policy
	CommandTimeout   time.Duration
	ConnectorTimeout time.Duration
	CleanupTimeout   time.Duration
	PollInterval     time.Duration
	OutageTimeout    time.Duration
	SpecsPerPage     int
	SpecsPerBatch    int
	BytesPerBatch    int
	QuotedBodyLimit  int
}

func (options Options) validate() error {
	if options.APIToken == "" {
		return errors.New("the GraphQL backend requires an API token")
	}

	if min(options.CommandTimeout, options.ConnectorTimeout, options.CleanupTimeout, options.PollInterval, options.OutageTimeout) <= 0 ||
		min(options.SpecsPerPage, options.SpecsPerBatch, options.BytesPerBatch, options.QuotedBodyLimit) <= 0 {
		return errors.New("every limit of the GraphQL backend must be positive")
	}

	return nil
}

// DefaultOptions returns the options for Estuary's production services, authenticated by apiToken.
func DefaultOptions(apiToken string) Options {
	return Options{
		APIURL:           "https://api.estuary.dev",
		EncryptionURL:    "https://config-encryption.estuary.dev",
		APIToken:         apiToken,
		HTTPPolicy:       httpclient.DefaultPolicy(),
		CommandTimeout:   5 * time.Minute,
		ConnectorTimeout: 20 * time.Minute,
		CleanupTimeout:   time.Minute,
		PollInterval:     time.Second,
		OutageTimeout:    5 * time.Minute,
		SpecsPerPage:     50,
		SpecsPerBatch:    100,
		BytesPerBatch:    1 << 20,
		QuotedBodyLimit:  2000,
	}
}
