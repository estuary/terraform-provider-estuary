package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/dekaf"
	"github.com/estuary/terraform-provider-estuary/internal/commons/httpclient"
	"github.com/estuary/terraform-provider-estuary/internal/commons/masking"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"gopkg.in/yaml.v3"
)

const (
	encryptConfigPath string = "/v1/encrypt-config"
	secretsKey        string = "secrets"
	triggersKey       string = "triggers"
)

// Dekaf endpoints run no image, but Estuary registers the schema of each variant under one.
const (
	dekafKey             string = "dekaf"
	dekafVariantKey      string = "variant"
	dekafImageRepository string = "ghcr.io/estuary/"
	dekafImageTag        string = ":v1"
)

type connectorSpecData struct {
	ConnectorSpec *struct {
		ImageTag           string          `json:"imageTag"`
		EndpointSpecSchema json.RawMessage `json:"endpointSpecSchema"`
	} `json:"connectorSpec"`
}

type encryptionRequest struct {
	Config any             `json:"config"`
	Schema json.RawMessage `json:"schema"`
}

// liveEndpoint decodes the endpoint config of a live model, by endpoint kind, without reordering its keys.
type liveEndpoint struct {
	Endpoint map[string]struct {
		Config json.RawMessage `json:"config"`
	} `json:"endpoint"`
}

// isSealed reports whether sops already encrypted value.
func isSealed(value any) bool {
	return utils.Lookup(value, catalog.SopsKey) != nil
}

// texts returns every text nested in value.
func texts(value any) []string {
	var found []string

	masking.VisitTexts(value, func(_ string, text string) {
		found = append(found, text)
	})

	return found
}

// countText returns how many of texts equal text.
func countText(texts []string, text string) int {
	var count int

	for _, candidate := range texts {
		if candidate == text {
			count++
		}
	}

	return count
}

// exposesSecret reports whether published holds a secret more often than the public fields of config do, secrets
// listing the value of each secret field.
func exposesSecret(published any, config any, secrets []string) bool {
	var publishedTexts []string = texts(published)
	var configTexts []string = texts(config)

	return slices.ContainsFunc(secrets, func(secret string) bool {
		var publicCopies int = max(0, countText(configTexts, secret)-countText(secrets, secret))

		return countText(publishedTexts, secret) > publicCopies
	})
}

// endpointKind returns the key of the endpoint of model and the image Estuary registers its config schema under.
func endpointKind(model map[string]any) (string, string) {
	if variant, isDekaf := utils.Lookup(model, catalog.EndpointKey, dekafKey)[dekafVariantKey].(string); isDekaf {
		return dekafKey, dekafImageRepository + dekaf.ConnectorName(dekaf.Variant(variant)) + dekafImageTag
	}

	return catalog.ConnectorKey, catalog.ConnectorImage(model)
}

// imageTag returns the tag or digest of a connector image with its separator, empty when it has none.
func imageTag(image string) string {
	var name string = image[strings.LastIndex(image, "/")+1:]

	if separator := strings.IndexAny(name, ":@"); separator >= 0 {
		return name[separator:]
	}

	return ""
}

// endpointSchema returns the endpoint schema of a connector image, which tells the secret fields of its config,
// warning when Estuary only has the one of its default tag.
func (client *Client) endpointSchema(ctx context.Context, image string) (json.RawMessage, error) {
	var requestedTag string = imageTag(image)

	if requestedTag == "" {
		return nil, fmt.Errorf("the connector image %q has no tag or digest", image)
	}

	found, err := execute[connectorSpecData](ctx, client, connectorSpecOperation, map[string]any{"image": image})

	if err != nil {
		return nil, err
	}

	if found.ConnectorSpec == nil || isNull(found.ConnectorSpec.EndpointSpecSchema) {
		return nil, fmt.Errorf("the connector image %q is unknown to Estuary, so its config can't be encrypted", image)
	}

	if resolvedTag := found.ConnectorSpec.ImageTag; resolvedTag != requestedTag {
		tflog.Warn(ctx, "Encrypting the endpoint config with the schema of the default image tag, as Estuary doesn't know the image's own", map[string]any{
			"image":       image,
			"default_tag": resolvedTag,
		})
	}

	return found.ConnectorSpec.EndpointSpecSchema, nil
}

// encryptConfig returns config encrypted. Its errors mask every text of config, which may hold secrets ctx doesn't
// carry, such as plaintext ones of the live spec.
func (client *Client) encryptConfig(ctx context.Context, image string, config any) (json.RawMessage, error) {
	schema, err := client.endpointSchema(ctx, image)

	if err != nil {
		return nil, err
	}

	encryptedConfig, err := client.encryption.Post(ctx, httpclient.Request{
		Path: encryptConfigPath,
		Body: encryptionRequest{
			Config: config,
			Schema: schema,
		},
		Idempotent: true,
	})

	if err != nil {
		return nil, client.withResponseBody(catalog.WithSecrets(ctx, texts(config)...), err)
	}

	document, err := decodeDocument(encryptedConfig)

	if err != nil {
		return nil, fmt.Errorf("decoding the encrypted config: %w", err)
	}

	if !isSealed(document) {
		return nil, errors.New("the encryption service returned a config that isn't encrypted")
	}

	if exposesSecret(document, config, catalog.Secrets(ctx)) {
		return nil, errors.New("the encryption service left a secret in plaintext, and publishing it would expose it: " +
			"the connector's schema may not mark its field as secret, so set the secret in one it does, such as under credentials")
	}

	return encryptedConfig, nil
}

// orderedConfig returns a sealed config in the key order of the live one of kind, which its sops signature covers.
func (client *Client) orderedConfig(ctx context.Context, name string, kind string, config any) (json.RawMessage, error) {
	var live liveEndpoint

	encodedConfig, err := json.Marshal(config)

	if err != nil {
		return nil, err
	}

	liveSpecs, err := client.liveSpecs(ctx, []string{name}, true)

	if err != nil {
		return nil, err
	}

	if model := liveSpecs[name].Model; !isNull(model) {
		if err := json.Unmarshal(model, &live); err != nil {
			return nil, fmt.Errorf("decoding the live endpoint: %w", err)
		}
	}

	if liveConfig := live.Endpoint[kind].Config; sameDocument(encodedConfig, liveConfig) {
		return liveConfig, nil
	}

	return encodedConfig, nil
}

// sealEndpoint encrypts the endpoint config of model, unless it is already sealed or takes its secrets by reference,
// failing when it would leave a ctx secret in plaintext.
func (client *Client) sealEndpoint(ctx context.Context, name string, model map[string]any) error {
	var sealedConfig json.RawMessage
	var err error

	kind, image := endpointKind(model)
	endpoint := utils.Lookup(model, catalog.EndpointKey, kind)

	if triggers := model[triggersKey]; triggers != nil && !isSealed(triggers) {
		return fmt.Errorf("the triggers of %s aren't encrypted, and publishing them would expose their secrets", name)
	}

	if endpoint == nil || len(utils.Lookup(model, secretsKey)) > 0 {
		if exposesSecret(model[catalog.EndpointKey], nil, catalog.Secrets(ctx)) {
			return fmt.Errorf("the endpoint config of %s can't be encrypted, and publishing it would expose its secrets: "+
				"a task with a secrets stanza must take every secret from it, so remove them from the configuration or remove the stanza", name)
		}

		return nil
	}

	if config := endpoint[catalog.ConfigKey]; isSealed(config) {
		sealedConfig, err = client.orderedConfig(ctx, name, kind, config)
	} else {
		sealedConfig, err = client.encryptConfig(ctx, image, config)
	}

	if err != nil {
		return fmt.Errorf("encrypting the endpoint config of %s: %w", name, err)
	}

	endpoint[catalog.ConfigKey] = sealedConfig

	return nil
}

// sealedDocument returns the document of spec with its endpoint sealed, logging message with the masked spec.
func (client *Client) sealedDocument(ctx context.Context, message string, name string, spec any) (map[string]any, error) {
	document, err := utils.YAMLDocument(spec)

	if err != nil {
		return nil, fmt.Errorf("decoding the spec of %s: %w", name, err)
	}

	content, err := yaml.Marshal(document)

	if err != nil {
		return nil, fmt.Errorf("encoding the spec of %s: %w", name, err)
	}

	tflog.Debug(ctx, message, map[string]any{
		"name": name,
		"spec": masking.Spec(content, masking.ContextPatterns(ctx, client.options.APIToken)),
	})

	return document, client.sealEndpoint(ctx, name, document)
}
