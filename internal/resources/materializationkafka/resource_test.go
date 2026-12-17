package materializationkafka

import (
	"reflect"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	commonkafka "github.com/estuary/terraform-provider-estuary/internal/catalog/common/kafka"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization/kafka"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// kafkaMaterializationJSONLive is a Kafka materialization of JSON messages as the dashboard publishes it: a sealed
// SASL password, explicit defaults, and bindings with their resource paths.
const kafkaMaterializationJSONLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/materialize-kafka:v1
			config:
				bootstrap_servers: broker-1.example.com:9092,broker-2.example.com:9092
				tls: system_certificates
				credentials:
					auth_type: user_password
					mechanism: SCRAM-SHA-512
					username: flow_materialize
					password_sops: ENC[AES256_GCM,data:abc,type:str]
				message_format: JSON
				compression: lz4
				avro_logical_types: true
				topic_partitions: 6
				topic_replication_factor: 3
				sops:
					gcp_kms:
						- resource_id: projects/example/locations/us-central1/keyRings/example/cryptoKeys/example
							created_at: "2026-01-01T00:00:00Z"
							enc: <encrypted>
					lastmodified: "2026-01-01T00:00:00Z"
					mac: ENC[AES256_GCM,data:ghi,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [orders]
				topic: orders
			source: acmeCo/shop/orders
			fields:
				recommended: true
		- resource:
				_meta:
					path: [customers]
				topic: customers
			source: acmeCo/shop/customers
			fields:
				recommended: true
			backfill: 1
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

// kafkaMaterializationAvroLive is a Kafka materialization of Avro messages, with the sealed password of its schema
// registry.
const kafkaMaterializationAvroLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/materialize-kafka:v1
			config:
				bootstrap_servers: broker-1.example.com:9092
				credentials:
					auth_type: user_password
					mechanism: PLAIN
					username: flow_materialize
					password_sops: ENC[AES256_GCM,data:abc,type:str]
				message_format: Avro
				schema_registry:
					endpoint: https://psrc-12345.us-east-2.aws.confluent.cloud
					username: registry-key
					password_sops: ENC[AES256_GCM,data:def,type:str]
				avro_logical_types: false
				sops:
					mac: ENC[AES256_GCM,data:ghi,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [orders]
				topic: orders
			source: acmeCo/shop/orders
			fields:
				recommended: true
	expectPubId: "11:22:33:44:55:66:77:88"
`

func kafkaMaterializationSpec(config kafka.Config, topics ...string) builder.MaterializationSpec[kafka.Config, kafka.Resource] {
	var spec builder.MaterializationSpec[kafka.Config, kafka.Resource] = builder.MaterializationSpec[kafka.Config, kafka.Resource]{
		Endpoint: endpoint.ConnectorSpec[kafka.Config]{Connector: endpoint.Connector[kafka.Config]{Image: kafka.Image, Config: config}},
	}

	for _, topic := range topics {
		spec.Bindings = append(spec.Bindings, materialization.Binding[kafka.Resource]{
			Resource: kafka.Resource{Topic: topic},
			Source:   materialization.BindingSource{Name: "acmeCo/shop/" + topic},
		})
	}

	return spec
}

func TestKafkaSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertMaterializationSamplesRoundTrip[kafka.Config, kafka.Resource](test, connector, "../../catalog/materialization/kafka/testdata")
}

func TestKafkaTopicsMatchIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesMatchIgnoringCase[kafka.Config, kafka.Resource](test, New, connector, "../../catalog/materialization/kafka/testdata")
}

func TestKafkaTopicsPairIgnoringCase(test *testing.T) {
	resourcetest.AssertTablesPairIgnoringCase[kafka.Config, kafka.Resource](test, New, connector, "../../catalog/materialization/kafka/testdata")
}

func TestKafkaMaterializationImportPlansNoChanges(test *testing.T) {
	var logicalTypes bool = true

	var config kafka.Config = kafka.Config{
		Connection:             commonkafka.Connection{BootstrapServers: "broker-1.example.com:9092,broker-2.example.com:9092", TLS: commonkafka.TLSSystemCertificates},
		Credentials:            kafka.Credentials{AuthType: commonkafka.AuthTypeUserPassword, SASL: commonkafka.SASL{Mechanism: commonkafka.SASLMechanismScramSHA512, Username: "flow_materialize"}},
		MessageFormat:          kafka.MessageFormatJSON,
		Compression:            kafka.CompressionLZ4,
		AvroLogicalTypes:       &logicalTypes,
		TopicPartitions:        6,
		TopicReplicationFactor: 3,
	}

	entry := resourcetest.NewMaterialization[kafka.Config, kafka.Resource](test, New, connector, kafkaMaterializationJSONLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/events/materialize-kafka", false)

	entry.AssertPlansNoChanges(test, "acmeCo/events", kafkaMaterializationSpec(config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/events", kafkaMaterializationSpec(config, "orders", "customers"), state)
}

// The schema registry password is a required attribute, so a materialization of Avro messages can't leave its secrets
// out: the first plan after the import shows their hashes, and the apply publishes the endpoint with the configured
// secrets, leaving the bindings as they are live.
func TestKafkaMaterializationImportWithASchemaRegistryPlansOnlyItsSecrets(test *testing.T) {
	var logicalTypes bool = false

	var config kafka.Config = kafka.Config{
		Connection:       commonkafka.Connection{BootstrapServers: "broker-1.example.com:9092"},
		Credentials:      kafka.Credentials{AuthType: commonkafka.AuthTypeUserPassword, SASL: commonkafka.SASL{Mechanism: commonkafka.SASLMechanismPlain, Username: "flow_materialize", Password: "<secret>"}},
		MessageFormat:    kafka.MessageFormatAvro,
		SchemaRegistry:   &kafka.SchemaRegistry{Endpoint: "https://psrc-12345.us-east-2.aws.confluent.cloud", Username: "registry-key", Password: "<registry-secret>"},
		AvroLogicalTypes: &logicalTypes,
	}

	entry := resourcetest.NewMaterialization[kafka.Config, kafka.Resource](test, New, connector, kafkaMaterializationAvroLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/events/materialize-kafka", false)

	entry.AssertPlansOnlySecretHashes(test, "acmeCo/events", kafkaMaterializationSpec(config), state,
		resourcetest.ConfigPath("credentials", "password"),
		resourcetest.ConfigPath("schema_registry", "password"),
	)

	var live []any = catalog.Bindings(entry.Backend.Live)

	published, _ := entry.Apply(test, "acmeCo/events", kafkaMaterializationSpec(config, "orders"), state)

	if !reflect.DeepEqual(catalog.Bindings(published), live) {
		test.Errorf("published bindings = %v, want the live ones, %v", catalog.Bindings(published), live)
	}

	var want map[string]any = map[string]any{
		"bootstrap_servers":  "broker-1.example.com:9092",
		"credentials":        map[string]any{"auth_type": "user_password", "mechanism": "PLAIN", "username": "flow_materialize", "password": "<secret>"},
		"message_format":     "Avro",
		"schema_registry":    map[string]any{"endpoint": "https://psrc-12345.us-east-2.aws.confluent.cloud", "username": "registry-key", "password": "<registry-secret>"},
		"avro_logical_types": false,
	}

	if config := utils.Lookup(published, catalog.EndpointKey, catalog.ConnectorKey, catalog.ConfigKey); !reflect.DeepEqual(config, want) {
		test.Errorf("published config = %v, want the live one with the configured secrets, %v", config, want)
	}
}

func TestKafkaSecretsAreWriteOnly(test *testing.T) {
	entry := resourcetest.NewMaterialization[kafka.Config, kafka.Resource](test, New, connector, "")

	entry.AssertWriteOnly(test, "events", kafkaMaterializationSpec(kafka.Config{
		Connection:     commonkafka.Connection{BootstrapServers: "broker-1.example.com:9092"},
		Credentials:    kafka.Credentials{AuthType: commonkafka.AuthTypeUserPassword, SASL: commonkafka.SASL{Mechanism: commonkafka.SASLMechanismPlain, Username: "flow_materialize", Password: "<secret>"}},
		MessageFormat:  kafka.MessageFormatAvro,
		SchemaRegistry: &kafka.SchemaRegistry{Endpoint: "https://registry.example.com", Username: "registry-key", Password: "<registry-secret>"},
	}),
		resourcetest.ConfigPath("credentials", "password"),
		resourcetest.ConfigPath("schema_registry", "password"),
	)
}
