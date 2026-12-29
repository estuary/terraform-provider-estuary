package graphql

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/estuarytest"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
)

func TestSealEndpoint(test *testing.T) {
	const sealedConfig string = `{"b_sops":"ENC[b]","a":1,"sops":{"mac":"x"}}`
	const sealedLive string = `{"endpoint":{"connector":{"config":` + sealedConfig + `},"dekaf":{"config":` + sealedConfig + `}}}`

	expectations := map[string]struct {
		model      string
		config     string
		operations []string
		encrypted  int
		image      string
		wantError  string
	}{
		"plaintext":            {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"password":"hunter2"}}}}`, config: `{"z":1,"sops":{}}`, operations: []string{"ConnectorSpec"}, encrypted: 1},
		"sealed like live":     {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"a":1,"b_sops":"ENC[b]","sops":{"mac":"x"}}}}}`, config: `{"b_sops":"ENC[b]","a":1,"sops":{"mac":"x"}}`, operations: []string{"LiveSpecs"}},
		"sealed otherwise":     {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"b_sops":"ENC[c]","a":1,"sops":{"mac":"y"}}}}}`, config: `{"a":1,"b_sops":"ENC[c]","sops":{"mac":"y"}}`, operations: []string{"LiveSpecs"}},
		"secrets by reference": {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"a":1}}},"secrets":{"acmeCo/password":"/password"}}`, config: `{"a":1}`},
		"unknown image":        {model: `{"endpoint":{"connector":{"image":"example/unknown:v1","config":{"a":1}}}}`, config: `{"a":1}`, operations: []string{"ConnectorSpec"}, wantError: "unknown to Estuary"},
		"untagged image":       {model: `{"endpoint":{"connector":{"image":"example/source","config":{"a":1}}}}`, config: `{"a":1}`, wantError: "has no tag"},
		"plaintext triggers":   {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"a":1}}},"triggers":{"config":[]}}`, config: `{"a":1}`, wantError: "triggers of acmeCo/orders aren't encrypted"},
		"plaintext reference":  {model: `{"endpoint":{"connector":{"image":"example/source:v1","config":{"password":"hunter2"}}},"secrets":{"acmeCo/token":"/token"}}`, config: `{"password":"hunter2"}`, wantError: "secrets stanza"},
		"plaintext Dekaf":      {model: `{"endpoint":{"dekaf":{"variant":"tinybird","config":{"token":"hunter2"}}}}`, config: `{"z":1,"sops":{}}`, operations: []string{"ConnectorSpec"}, encrypted: 1, image: "ghcr.io/estuary/dekaf-tinybird:v1"},
		"sealed Dekaf":         {model: `{"endpoint":{"dekaf":{"variant":"tinybird","config":{"a":1,"b_sops":"ENC[b]","sops":{"mac":"x"}}}}}`, config: `{"b_sops":"ENC[b]","a":1,"sops":{"mac":"x"}}`, operations: []string{"LiveSpecs"}},
		"other endpoint":       {model: `{"endpoint":{"local":{"config":{"a":1}}}}`, config: `{"a":1}`},
		"plaintext elsewhere":  {model: `{"endpoint":{"local":{"config":{"hosts":["hunter2"]}}}}`, config: `{"hosts":["hunter2"]}`, wantError: "can't be encrypted"},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{
			Live:            map[string]estuarytest.LiveSpec{"acmeCo/orders": {CatalogType: captureType, Model: json.RawMessage(sealedLive)}},
			EncryptionReply: `{"z":1,"sops":{}}`,
		}
		var published liveEndpoint

		model, err := decodeDocument([]byte(expected.model))

		if err != nil {
			test.Fatal(err)
		}

		err = startClient(test, estuary).sealEndpoint(catalog.WithSecrets(context.Background(), "hunter2"), "acmeCo/orders", model)

		if expected.wantError == "" && err != nil || expected.wantError != "" && (err == nil || !strings.Contains(err.Error(), expected.wantError)) {
			test.Errorf("%s: error = %v, want %q", name, err, expected.wantError)
		}

		content, err := json.Marshal(model)

		if err != nil {
			test.Fatal(err)
		}

		if err := json.Unmarshal(content, &published); err != nil {
			test.Fatal(err)
		}

		for _, endpoint := range published.Endpoint {
			if config := string(endpoint.Config); config != expected.config {
				test.Errorf("%s: config = %s, want %s", name, config, expected.config)
			}
		}

		if image := estuary.Variables["ConnectorSpec"]["image"]; expected.image != "" && image != expected.image {
			test.Errorf("%s: schema of %v, want of %s", name, image, expected.image)
		}

		if !reflect.DeepEqual(estuary.Operations, expected.operations) || len(estuary.Encrypted) != expected.encrypted {
			test.Errorf("%s: operations = %v with %d encryptions, want %v with %d", name, estuary.Operations, len(estuary.Encrypted), expected.operations, expected.encrypted)
		}
	}
}

func TestEncryptionErrorsMaskTheEchoedConfig(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{EncryptionStatus: 400, EncryptionReply: `{"error":"invalid port","instanceValue":{"password":"hunter2"}}`}
	var spec catalog.RawMaterialization = catalog.RawMaterialization{
		"endpoint": map[string]any{"connector": map[string]any{"image": "example/materialize:v1", "config": map[string]any{"password": "hunter2"}}},
		"bindings": []any{},
	}

	err := startClient(test, estuary).PublishMaterialization(catalog.WithSecrets(context.Background(), "hunter2"), "acmeCo/materialize", "", spec)

	if err == nil || !strings.Contains(err.Error(), "invalid port") || strings.Contains(err.Error(), "hunter2") {
		test.Errorf("error = %v, want the masked encryption error", err)
	}

	estuary.AssertOperations(test, "ConnectorSpec")
}

func TestUnencryptedConfigsAreNeverPublished(test *testing.T) {
	var estuary *estuarytest.Estuary = &estuarytest.Estuary{EncryptionReply: `{"password":"hunter2"}`}
	var spec catalog.RawMaterialization = catalog.RawMaterialization{
		"endpoint": map[string]any{"connector": map[string]any{"image": "example/materialize:v1", "config": map[string]any{"password": "hunter2"}}},
		"bindings": []any{},
	}

	err := startClient(test, estuary).PublishMaterialization(context.Background(), "acmeCo/materialize", "", spec)

	if err == nil || !strings.Contains(err.Error(), "isn't encrypted") || strings.Contains(err.Error(), "hunter2") {
		test.Errorf("error = %v, want the unencrypted reply refused without quoting it", err)
	}

	estuary.AssertOperations(test, "ConnectorSpec")
}

func TestPartlyEncryptedConfigsAreNeverPublished(test *testing.T) {
	expectations := map[string]struct {
		config  string
		reply   string
		secrets []string
		refused bool
	}{
		"every secret sealed":          {config: `{"user":"orders","password":"hunter2"}`, reply: `{"user":"orders","password_sops":"ENC[a]","sops":{}}`, secrets: []string{"hunter2"}},
		"token expiry left readable":   {config: `{"access_token":"hunter2","access_token_expires_at":"2026-01-01T00:30:00Z"}`, reply: `{"access_token_sops":"ENC[a]","access_token_expires_at":"2026-01-01T00:30:00Z","sops":{}}`, secrets: []string{"hunter2"}},
		"secret left":                  {config: `{"password":"hunter2","token":"hunter3"}`, reply: `{"password":"hunter2","token_sops":"ENC[a]","sops":{}}`, secrets: []string{"hunter2", "hunter3"}, refused: true},
		"nested secret left":           {config: `{"headers":[{"value":"hunter2"}],"token":"hunter3"}`, reply: `{"headers":[{"value":"hunter2"}],"token_sops":"ENC[a]","sops":{}}`, secrets: []string{"hunter2", "hunter3"}, refused: true},
		"user named like the password": {config: `{"user":"hunter2","password":"hunter2"}`, reply: `{"user":"hunter2","password_sops":"ENC[a]","sops":{}}`, secrets: []string{"hunter2"}},
		"password left like the user":  {config: `{"user":"hunter2","password":"hunter2"}`, reply: `{"user":"hunter2","password":"hunter2","sops":{}}`, secrets: []string{"hunter2"}, refused: true},
		"one of two equal secrets":     {config: `{"password":"hunter2","token":"hunter2"}`, reply: `{"password":"hunter2","token_sops":"ENC[a]","sops":{}}`, secrets: []string{"hunter2", "hunter2"}, refused: true},
	}

	for name, expected := range expectations {
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{EncryptionReply: expected.reply}

		config, err := decodeDocument([]byte(expected.config))

		if err != nil {
			test.Fatal(err)
		}

		var spec catalog.RawMaterialization = catalog.RawMaterialization{
			"endpoint": map[string]any{"connector": map[string]any{"image": "example/materialize:v1", "config": config}},
			"bindings": []any{},
		}

		var client *Client = startClient(test, estuary)
		var ctx context.Context = catalog.WithSecrets(context.Background(), expected.secrets...)

		err = client.PublishMaterialization(ctx, "acmeCo/materialize", "", spec)

		if !expected.refused {
			if err != nil {
				test.Errorf("%s: error = %v, want it published", name, err)
			}

			continue
		}

		_, validationErr := client.ResourcePaths(ctx, "acmeCo/materialize", "", spec)
		_, discoveryErr := client.DiscoverCapture(ctx, "acmeCo/capture", "", catalog.RawCapture(spec))

		for operation, err := range map[string]error{"publication": err, "validation": validationErr, "discovery": discoveryErr} {
			if err == nil || !strings.Contains(err.Error(), "left a secret in plaintext") || strings.Contains(err.Error(), "hunter") {
				test.Errorf("%s: %s error = %v, want the reply refused without quoting it", name, operation, err)
			}
		}

		estuary.AssertOperations(test, "ConnectorSpec", "ConnectorSpec", "ConnectorSpec")
	}
}

func TestImageTag(test *testing.T) {
	expectations := map[string]string{
		"ghcr.io/estuary/source-example:v1":            ":v1",
		"registry.example:5000/source-example:v1":      ":v1",
		"registry.example:5000/source-example":         "",
		"ghcr.io/estuary/source-example@sha256:abc":    "@sha256:abc",
		"ghcr.io/estuary/source-example:v1@sha256:abc": ":v1@sha256:abc",
		"source-example:v1":                            ":v1",
		"":                                             "",
	}

	for image, want := range expectations {
		if tag := imageTag(image); tag != want {
			test.Errorf("tag of %q = %q, want %q", image, tag, want)
		}
	}
}

func TestUnknownImageTagsWarn(test *testing.T) {
	expectations := map[string]struct {
		defaultTag string
		warned     bool
	}{
		"known tag":   {":dev", false},
		"unknown tag": {":v1", true},
	}

	for name, expected := range expectations {
		var output bytes.Buffer
		var estuary *estuarytest.Estuary = &estuarytest.Estuary{DefaultImageTag: expected.defaultTag}

		schema, err := startClient(test, estuary).endpointSchema(tflogtest.RootLogger(context.Background(), &output), "example/source:dev")

		if err != nil || isNull(schema) {
			test.Errorf("%s: schema = %s, error = %v, want the schema Estuary has", name, schema, err)
		}

		if warned := strings.Contains(output.String(), `"@level":"warn"`) && strings.Contains(output.String(), `"default_tag":":v1"`); warned != expected.warned {
			test.Errorf("%s: warned = %t, want %t: %s", name, warned, expected.warned, output.String())
		}
	}
}

func TestEncryptionErrorsMaskSecretsOutsideTheContext(test *testing.T) {
	const reply string = `{"error":"invalid port","instanceValue":{"token":"hunter2","hosts":["hunter2-replica"]}}`

	expectations := map[string]map[string]any{
		"connector": {"connector": map[string]any{"image": "example/materialize:v1", "config": map[string]any{"token": "hunter2", "hosts": []any{"hunter2-replica"}}}},
		"dekaf":     {"dekaf": map[string]any{"variant": "tinybird", "config": map[string]any{"token": "hunter2", "hosts": []any{"hunter2-replica"}}}},
	}

	for name, endpoint := range expectations {
		var client *Client = startClient(test, &estuarytest.Estuary{EncryptionStatus: 400, EncryptionReply: reply})
		var spec catalog.RawMaterialization = catalog.RawMaterialization{"endpoint": endpoint, "bindings": []any{}}

		_, validationErr := client.ResourcePaths(context.Background(), "acmeCo/materialize", "", spec)

		for operation, err := range map[string]error{
			"validation":  validationErr,
			"publication": client.PublishMaterialization(context.Background(), "acmeCo/materialize", "", spec),
		} {
			if err == nil || !strings.Contains(err.Error(), "invalid port") || strings.Contains(err.Error(), "hunter2") {
				test.Errorf("%s of a %s endpoint: error = %v, want the encryption error without the secrets sent", operation, name, err)
			}
		}
	}
}
