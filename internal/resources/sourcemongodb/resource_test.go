package sourcemongodb

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mongodb"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// documentDBLive is an Amazon DocumentDB capture as the dashboard publishes it: a sealed password, explicit
// defaults, and batch bindings with their resource paths.
const documentDBLive string = `
	autoDiscover:
		addNewBindings: true
		evolveIncompatibleCollections: true
	endpoint:
		connector:
			image: ghcr.io/estuary/source-amazon-documentdb:v3
			config:
				address: mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017
				user: flow_capture
				password_sops: ENC[AES256_GCM,data:abc,type:str]
				database: shop
				batchAndChangeStream: false
				pollSchedule: 6h
				sops:
					gcp_kms:
						- resource_id: projects/example/locations/us-central1/keyRings/example/cryptoKeys/example
							created_at: "2026-01-01T00:00:00Z"
							enc: <encrypted>
					lastmodified: "2026-01-01T00:00:00Z"
					mac: ENC[AES256_GCM,data:def,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [shop, orders]
				database: shop
				collection: orders
				captureMode: Batch Incremental
				cursorField: updatedAt
				pollSchedule: 15m
			target: acmeCo/shop/orders
			backfill: 1
		- resource:
				_meta:
					path: [shop, countries]
				database: shop
				collection: countries
				captureMode: Batch Snapshot
				cursorField: _id
			target: acmeCo/shop/countries
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

// documentDBTunnelLive is an Amazon DocumentDB capture behind an SSH tunnel whose host keys are set.
const documentDBTunnelLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-amazon-documentdb:v3
			config:
				address: mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017
				user: flow_capture
				password_sops: ENC[AES256_GCM,data:abc,type:str]
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						privateKey_sops: ENC[AES256_GCM,data:ghi,type:str]
						knownHosts: bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX
				sops:
					mac: ENC[AES256_GCM,data:def,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [shop, orders]
				database: shop
				collection: orders
				captureMode: Batch Snapshot
				cursorField: _id
			target: acmeCo/shop/orders
	expectPubId: "11:22:33:44:55:66:77:88"
`

func documentDBSpec(discovers bool, config mongodb.Config, bindings ...capture.Binding[mongodb.Resource]) builder.CaptureSpec[mongodb.Config, mongodb.Resource] {
	var spec builder.CaptureSpec[mongodb.Config, mongodb.Resource] = builder.CaptureSpec[mongodb.Config, mongodb.Resource]{
		Endpoint: endpoint.ConnectorSpec[mongodb.Config]{Connector: endpoint.Connector[mongodb.Config]{Image: mongodb.ImageAmazonDocumentDB, Config: config}},
		Bindings: bindings,
	}

	if discovers {
		spec.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true, EvolveIncompatibleCollections: true}
	}

	return spec
}

func TestDocumentDBSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[mongodb.Config, mongodb.Resource](test, documentDB, "../../catalog/capture/mongodb/testdata")
}

// The MongoDB spec requires password, so the configuration of an imported capture sets it: the first plan after the
// import shows only its hash, and the apply publishes the endpoint with the configured password, leaving the bindings
// as they are live.
func TestDocumentDBImportPlansOnlyItsPassword(test *testing.T) {
	var config mongodb.Config = mongodb.Config{
		Address:      "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		User:         "flow_capture",
		Password:     "<secret>",
		Database:     "shop",
		PollSchedule: "6h",
	}

	entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, NewDocumentDB, documentDB, documentDBLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-documentdb", false)

	entry.AssertPlansOnlySecretHashes(test, "acmeCo/shop", documentDBSpec(true, config), state, resourcetest.ConfigPath("password"))

	var live []any = catalog.Bindings(entry.Backend.Live)

	published, _ := entry.Apply(test, "acmeCo/shop", documentDBSpec(true, config,
		capture.Binding[mongodb.Resource]{
			Resource: mongodb.Resource{Database: "shop", Collection: "orders", CaptureMode: mongodb.CaptureModeBatchIncremental, CursorField: "updatedAt", PollSchedule: "15m"},
			Target:   "acmeCo/shop/orders",
		},
		capture.Binding[mongodb.Resource]{
			Resource: mongodb.Resource{Database: "shop", Collection: "countries", CaptureMode: mongodb.CaptureModeBatchSnapshot, CursorField: "_id"},
			Target:   "acmeCo/shop/countries",
		},
	), state)

	if !reflect.DeepEqual(catalog.Bindings(published), live) {
		test.Errorf("published bindings = %v, want the live ones, %v", catalog.Bindings(published), live)
	}

	var want map[string]any = map[string]any{
		"address":      "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		"user":         "flow_capture",
		"password":     "<secret>",
		"database":     "shop",
		"pollSchedule": "6h",
	}

	if config := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey); !reflect.DeepEqual(config, want) {
		test.Errorf("published config = %v, want the live one with the configured password, %v", config, want)
	}
}

// TestDocumentDBImportKeepsTheSkippedHostKeyVerificationOfItsTunnel checks that a live skipHostKeyVerification is
// imported, so keeping it plans only the secret hashes, and the apply publishes the tunnel without host keys.
func TestDocumentDBImportKeepsTheSkippedHostKeyVerificationOfItsTunnel(test *testing.T) {
	var config mongodb.Config = mongodb.Config{
		Address:  "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		User:     "flow_capture",
		Password: "<secret>",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:              "<private-key>",
			SkipHostKeyVerification: true,
		}},
	}

	entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, NewDocumentDB, documentDB, documentDBTunnelLive)

	var forwarding map[string]any = utils.Lookup(entry.Backend.Live, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "networkTunnel", "sshForwarding")

	delete(forwarding, "knownHosts")

	forwarding["skipHostKeyVerification"] = true

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-documentdb", false)

	entry.AssertPlansOnlySecretHashes(test, "acmeCo/shop", documentDBSpec(false, config), state,
		resourcetest.ConfigPath("password"),
		resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
	)

	published, _ := entry.Apply(test, "acmeCo/shop", documentDBSpec(false, config), state)

	var want map[string]any = map[string]any{
		"sshEndpoint":             "ssh://ec2-user@bastion.example.com:22",
		"privateKey":              "<private-key>",
		"skipHostKeyVerification": true,
	}

	if forwarding := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "networkTunnel", "sshForwarding"); !reflect.DeepEqual(forwarding, want) {
		test.Errorf("published sshForwarding = %v, want the configured tunnel without host keys, %v", forwarding, want)
	}
}

// TestDocumentDBImportReadsABlankKnownHostsAsUnset checks that a blank live knownHosts, empty or only whitespace,
// imports as unset, as the connectors read it, so a configuration that skips verification plans only the secret hashes.
func TestDocumentDBImportReadsABlankKnownHostsAsUnset(test *testing.T) {
	var config mongodb.Config = mongodb.Config{
		Address:  "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		User:     "flow_capture",
		Password: "<secret>",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:              "<private-key>",
			SkipHostKeyVerification: true,
		}},
	}

	for _, blank := range []string{"", " ", "\n", " \t\n\t"} {
		entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, NewDocumentDB, documentDB, documentDBTunnelLive)

		var forwarding map[string]any = utils.Lookup(entry.Backend.Live, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "networkTunnel", "sshForwarding")

		forwarding["knownHosts"] = blank
		forwarding["skipHostKeyVerification"] = true

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-documentdb", false)

		entry.AssertPlansOnlySecretHashes(test, "acmeCo/shop", documentDBSpec(false, config), state,
			resourcetest.ConfigPath("password"),
			resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
		)
	}
}

// TestDocumentDBApplyPublishesTheSkippedHostKeyVerificationOfAPinnedTunnel checks that a skip Estuary pinned in the sops
// overlay isn't imported, and the apply publishes the configured skip_host_key_verification.
func TestDocumentDBApplyPublishesTheSkippedHostKeyVerificationOfAPinnedTunnel(test *testing.T) {
	var skipPath *tftypes.AttributePath = resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "skip_host_key_verification")

	var config mongodb.Config = mongodb.Config{
		Address:  "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		User:     "flow_capture",
		Password: "<secret>",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:              "<private-key>",
			SkipHostKeyVerification: true,
		}},
	}

	entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, NewDocumentDB, documentDB, documentDBTunnelLive)

	var live map[string]any = utils.Lookup(entry.Backend.Live, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey)

	delete(utils.Lookup(live, "networkTunnel", "sshForwarding"), "knownHosts")

	utils.Lookup(live, "sops")["overlay"] = map[string]any{
		"networkTunnel": map[string]any{"sshForwarding": map[string]any{"skipHostKeyVerification": true}},
	}

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-documentdb", false)

	skipped, _, err := tftypes.WalkAttributePath(state, skipPath)

	if value, isValue := skipped.(tftypes.Value); err != nil || !isValue || !value.IsNull() {
		test.Errorf("imported %s = %v (%v), want null", skipPath, skipped, err)
	}

	published, _ := entry.Apply(test, "acmeCo/shop", documentDBSpec(false, config), state)

	var want map[string]any = map[string]any{
		"sshEndpoint":             "ssh://ec2-user@bastion.example.com:22",
		"privateKey":              "<private-key>",
		"skipHostKeyVerification": true,
	}

	if forwarding := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "networkTunnel", "sshForwarding"); !reflect.DeepEqual(forwarding, want) {
		test.Errorf("published sshForwarding = %v, want the configured tunnel without host keys, %v", forwarding, want)
	}

	// Publishing the overlay would keep Estuary's pinned skip, whatever the configuration sets.
	if sops, found := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey)["sops"]; found {
		test.Errorf("published config holds sops = %v, want none", sops)
	}
}

// The SSH host keys of a tunnel are imported like the rest of the endpoint, and the first apply, which publishes the
// endpoint for its required secrets, publishes them as configured.
func TestDocumentDBImportKeepsTheHostKeysOfItsTunnel(test *testing.T) {
	var config mongodb.Config = mongodb.Config{
		Address:  "mongodb://acme.cluster-abc123.us-east-1.docdb.amazonaws.com:27017",
		User:     "flow_capture",
		Password: "<secret>",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "<private-key>",
			KnownHosts:  "bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX",
		}},
	}

	entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, NewDocumentDB, documentDB, documentDBTunnelLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/source-amazon-documentdb", false)

	entry.AssertPlansOnlySecretHashes(test, "acmeCo/shop", documentDBSpec(false, config), state,
		resourcetest.ConfigPath("password"),
		resourcetest.ConfigPath("network_tunnel", "ssh_forwarding", "private_key"),
	)

	published, _ := entry.Apply(test, "acmeCo/shop", documentDBSpec(false, config), state)

	var want map[string]any = map[string]any{
		"sshEndpoint": "ssh://ec2-user@bastion.example.com:22",
		"privateKey":  "<private-key>",
		"knownHosts":  "bastion.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICgvE6rQYkfQGXKCdDuM5E0v1DG4uDzGqizWTZBE/9QX",
	}

	if forwarding := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey, "networkTunnel", "sshForwarding"); !reflect.DeepEqual(forwarding, want) {
		test.Errorf("published sshForwarding = %v, want the configured tunnel with its host keys, %v", forwarding, want)
	}
}

// secretsLive is a capture through an SSH tunnel, without bindings, whose image each variant fills in.
const secretsLive string = `
	endpoint:
		connector:
			image: %s
			config:
				address: mongodb://db.example.com:27017
				user: flow_capture
				networkTunnel:
					sshForwarding:
						sshEndpoint: ssh://ec2-user@bastion.example.com:22
						skipHostKeyVerification: true
	bindings: []
	expectPubId: "11:22:33:44:55:66:77:88"
`

// TestDiagnosticsHideSecrets checks that no diagnostic quotes a secret or names an attribute whose source holds
// one, which Terraform would print.
func TestDiagnosticsHideSecrets(test *testing.T) {
	var unverified mongodb.Config = mongodb.Config{
		Address:  "mongodb://flow_capture:hunter2@db.example.com:27017",
		User:     "flow_capture",
		Password: "hunter2",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint: "ssh://ec2-user@bastion.example.com:22",
			PrivateKey:  "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
		}},
	}

	var tunnelPassword mongodb.Config = mongodb.Config{
		Address:  "mongodb://db.example.com:27017",
		User:     "flow_capture",
		Password: "hunter2",
		NetworkTunnel: &endpoint.NetworkTunnel{SSHForwarding: &endpoint.SSHForwarding{
			SSHEndpoint:             "ssh://ec2-user:hunter2@bastion.example.com:22",
			PrivateKey:              "-----BEGIN OPENSSH PRIVATE KEY-----\nhunter2\n-----END OPENSSH PRIVATE KEY-----",
			SkipHostKeyVerification: true,
		}},
	}

	for _, variant := range variants {
		entry := resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image))

		var state tftypes.Value = entry.ImportState(test, "acmeCo/shop/"+variant.Connector.ConnectorName, false)

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mongodb.Config, mongodb.Resource]{
			Endpoint: endpoint.ConnectorSpec[mongodb.Config]{Connector: endpoint.Connector[mongodb.Config]{Image: variant.Connector.Image, Config: unverified}},
		}, state, "hunter2", "Invalid configuration", "Credentials in connection string", "Secret changed")

		entry.AssertDiagnosticsHideSecrets(test, "acmeCo/shop", builder.CaptureSpec[mongodb.Config, mongodb.Resource]{
			Endpoint: endpoint.ConnectorSpec[mongodb.Config]{Connector: endpoint.Connector[mongodb.Config]{Image: variant.Connector.Image, Config: tunnelPassword}},
		}, state, "hunter2", "Password in connection string", "Secret changed")
	}
}

// variants are the resources of the connector, one per image.
var variants []resourcetest.Variant = []resourcetest.Variant{
	{Factory: New, Connector: connector},
	{Factory: NewDocumentDB, Connector: documentDB},
}

// TestHostKeyRule checks the SSH host key rule on the tunnel of each sample, for every variant.
func TestHostKeyRule(test *testing.T) {
	var samples map[string]builder.CaptureSpec[mongodb.Config, mongodb.Resource] = resourcetest.CaptureSamples[builder.CaptureSpec[mongodb.Config, mongodb.Resource]](test, "../../catalog/capture/mongodb/testdata")

	for _, variant := range variants {
		resourcetest.NewCapture[mongodb.Config, mongodb.Resource](test, variant.Factory, variant.Connector, fmt.Sprintf(secretsLive, variant.Connector.Image)).AssertHostKeyRule(test, samples)
	}
}
