package sourcezendesksupport

import (
	"slices"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/native"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/zendesksupport"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// zendeskSupportLive is a Zendesk Support capture created through the dashboard login: the sealed credentials of
// Estuary's OAuth client, the expiry of its access token, and discovered bindings with their resource paths.
const zendeskSupportLive string = `
	autoDiscover:
		addNewBindings: true
		evolveIncompatibleCollections: true
	endpoint:
		connector:
			image: ghcr.io/estuary/source-zendesk-support-native:v1
			config:
				subdomain: acme
				start_date: "2024-01-01T00:00:00Z"
				credentials:
					credentials_title: OAuth Credentials
					client_id_sops: ENC[AES256_GCM,data:abc,type:str]
					client_secret_sops: ENC[AES256_GCM,data:def,type:str]
					refresh_token_sops: ENC[AES256_GCM,data:ghi,type:str]
					access_token_sops: ENC[AES256_GCM,data:jkl,type:str]
					access_token_expires_at: "2026-01-01T00:30:00Z"
				sops:
					gcp_kms:
						- resource_id: projects/example/locations/us-central1/keyRings/example/cryptoKeys/example
							created_at: "2026-01-01T00:00:00Z"
							enc: <encrypted>
					lastmodified: "2026-01-01T00:00:00Z"
					mac: ENC[AES256_GCM,data:mno,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [tickets]
				name: tickets
				interval: PT5M
			target: acmeCo/zendesk/tickets
			backfill: 1
		- resource:
				_meta:
					path: [users]
				name: users
				interval: PT5M
			target: acmeCo/zendesk/users
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

// zendeskSupportAPITokenLive is a Zendesk Support capture authenticating with an email and an API token.
const zendeskSupportAPITokenLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-zendesk-support-native:v1
			config:
				subdomain: acme
				credentials:
					credentials_title: Email & API Token
					username: support-bot@acme.example
					password_sops: ENC[AES256_GCM,data:abc,type:str]
				sops:
					mac: ENC[AES256_GCM,data:mno,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [tickets]
				name: tickets
				interval: PT5M
			target: acmeCo/zendesk/tickets
`

func zendeskSupportSpec(discovers bool, config zendesksupport.Config, bindings ...capture.Binding[zendesksupport.Resource]) builder.CaptureSpec[zendesksupport.Config, zendesksupport.Resource] {
	var spec builder.CaptureSpec[zendesksupport.Config, zendesksupport.Resource] = builder.CaptureSpec[zendesksupport.Config, zendesksupport.Resource]{
		Endpoint: endpoint.ConnectorSpec[zendesksupport.Config]{Connector: endpoint.Connector[zendesksupport.Config]{Image: zendesksupport.Image, Config: config}},
		Bindings: bindings,
	}

	if discovers {
		spec.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true, EvolveIncompatibleCollections: true}
	}

	return spec
}

func zendeskSupportBinding(name string) capture.Binding[zendesksupport.Resource] {
	return capture.Binding[zendesksupport.Resource]{
		Resource: zendesksupport.Resource{Name: name, Interval: "PT5M"},
		Target:   "acmeCo/zendesk/" + name,
	}
}

// rotateZendeskSupportTokens rewrites the live spec as the connector does when it refreshes its access token: new
// encrypted tokens, a new expiry, new sops metadata and a new publication.
func rotateZendeskSupportTokens(live map[string]any) {
	var config map[string]any = utils.Lookup(live, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey)
	var credentials map[string]any = utils.Lookup(config, "credentials")
	var sops map[string]any = utils.Lookup(config, "sops")

	credentials["refresh_token_sops"] = "ENC[AES256_GCM,data:rotated-refresh,type:str]"
	credentials["access_token_sops"] = "ENC[AES256_GCM,data:rotated-access,type:str]"
	credentials["access_token_expires_at"] = "2026-01-01T01:00:00Z"
	sops["lastmodified"] = "2026-01-01T00:30:00Z"
	sops["mac"] = "ENC[AES256_GCM,data:rotated-mac,type:str]"

	live[catalog.ExpectPubIDKey] = "11:22:33:44:55:66:77:99"
}

func TestZendeskSupportSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[zendesksupport.Config, zendesksupport.Resource](test, connector, "../../catalog/capture/zendesksupport/testdata")
}

func TestZendeskSupportImportPlansNoChanges(test *testing.T) {
	var config zendesksupport.Config = zendesksupport.Config{
		Subdomain:   "acme",
		Credentials: zendesksupport.Credentials{Title: zendesksupport.CredentialsTitleAPIToken, Username: "support-bot@acme.example"},
	}

	entry := resourcetest.NewCapture[zendesksupport.Config, zendesksupport.Resource](test, New, connector, zendeskSupportAPITokenLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/support/source-zendesk-support-native", false)

	entry.AssertPlansNoChanges(test, "acmeCo/support", zendeskSupportSpec(false, config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/support", zendeskSupportSpec(false, config, zendeskSupportBinding("tickets")), state)
}

// A capture created through the dashboard login imports with its OAuth secrets left out of the configuration, and
// keeps planning no changes after the connector rotates its tokens.
func TestZendeskSupportImportOfADashboardLoginPlansNoChangesAcrossRotations(test *testing.T) {
	var config zendesksupport.Config = zendesksupport.Config{
		Subdomain:   "acme",
		StartDate:   "2024-01-01T00:00:00Z",
		Credentials: zendesksupport.Credentials{Title: native.CredentialsTitleOAuth},
	}
	var declared builder.CaptureSpec[zendesksupport.Config, zendesksupport.Resource] = zendeskSupportSpec(true, config, zendeskSupportBinding("tickets"), zendeskSupportBinding("users"))

	entry := resourcetest.NewCapture[zendesksupport.Config, zendesksupport.Resource](test, New, connector, zendeskSupportLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/support/source-zendesk-support-native", false)

	entry.AssertPlansNoChanges(test, "acmeCo/support", zendeskSupportSpec(true, config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/support", declared, state)

	rotateZendeskSupportTokens(entry.Backend.Live)

	var refreshed tftypes.Value = entry.Refresh(test, state)

	if !refreshed.Equal(state) {
		test.Errorf("refreshed state differs after the rotation, want the rotated tokens and their expiry out of state:\n%s", resourcetest.ValueDifferences(refreshed, state))
	}

	entry.AssertPlansNoChanges(test, "acmeCo/support", zendeskSupportSpec(true, config), refreshed)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/support", declared, refreshed)
}

func TestZendeskSupportSecretsAreWriteOnly(test *testing.T) {
	var spec builder.CaptureSpec[zendesksupport.Config, zendesksupport.Resource] = zendeskSupportSpec(false, zendesksupport.Config{
		Subdomain: "acme",
		Credentials: zendesksupport.Credentials{
			Username:             "support-bot@acme.example",
			Password:             "<api-token>",
			OAuthClient:          native.OAuthClient{ClientID: "<client-id>", ClientSecret: "<client-secret>"},
			RefreshToken:         "<refresh-token>",
			AccessToken:          "<access-token>",
			AccessTokenExpiresAt: "2026-01-01T00:30:00Z",
		},
	})

	entry := resourcetest.NewCapture[zendesksupport.Config, zendesksupport.Resource](test, New, connector, "")

	entry.AssertWriteOnly(test, "support", spec,
		resourcetest.ConfigPath("credentials", "password"),
		resourcetest.ConfigPath("credentials", "client_id"),
		resourcetest.ConfigPath("credentials", "client_secret"),
		resourcetest.ConfigPath("credentials", "refresh_token"),
		resourcetest.ConfigPath("credentials", "access_token"),
		resourcetest.ConfigPath("credentials", "access_token_expires_at"),
	)

	for _, name := range []string{"credentials_title", "username"} {
		if path := resourcetest.ConfigPath("credentials", name); entry.WriteOnly(path) {
			test.Errorf("%s is a secret, want it readable in state", path)
		}
	}
}

// Backends refuse to publish a secret in plaintext, and the connector's schema leaves the expiry readable.
func TestZendeskSupportTokenExpiryIsNotASecretForBackends(test *testing.T) {
	var credentials zendesksupport.Credentials = zendesksupport.Credentials{
		Title:                native.CredentialsTitleOAuth,
		OAuthClient:          native.OAuthClient{ClientID: "<client-id>", ClientSecret: "<client-secret>"},
		RefreshToken:         "<refresh-token>",
		AccessToken:          "<access-token>",
		AccessTokenExpiresAt: "2026-01-01T02:00:00Z",
	}
	var want []string = []string{credentials.AccessToken, credentials.ClientID, credentials.ClientSecret, credentials.RefreshToken}

	entry := resourcetest.NewCapture[zendesksupport.Config, zendesksupport.Resource](test, New, connector, zendeskSupportLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/support/source-zendesk-support-native", false)

	published, _ := entry.Apply(test, "acmeCo/support", zendeskSupportSpec(true, zendesksupport.Config{Subdomain: "acme", Credentials: credentials}), state)

	var publishedCredentials map[string]any = utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "credentials")

	if publishedCredentials["access_token_expires_at"] != credentials.AccessTokenExpiresAt {
		test.Errorf("published access_token_expires_at = %v, want the configured %s", publishedCredentials["access_token_expires_at"], credentials.AccessTokenExpiresAt)
	}

	if secrets := slices.Sorted(slices.Values(entry.Backend.Secrets)); !slices.Equal(secrets, want) {
		test.Errorf("secrets given to the backend = %q, want %q", secrets, want)
	}
}

// The connector replaces its OAuth tokens, which the builder only accepts from a connector marked as rotating them.
func TestConnectorRotatesSecrets(test *testing.T) {
	if !connector.RotatesSecrets {
		test.Error("the connector doesn't rotate secrets, want the OAuth tokens it replaces not to be drift")
	}
}
