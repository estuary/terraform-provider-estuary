package sourcekafka

import (
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/kafka"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/common/endpoint"
	commonkafka "github.com/estuary/terraform-provider-estuary/internal/catalog/common/kafka"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/resourcetest"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// kafkaCaptureLive is a Kafka capture as the dashboard publishes it: sealed SASL and schema registry passwords, the
// default TLS setting, and discovered bindings with their resource paths.
const kafkaCaptureLive string = `
	autoDiscover:
		addNewBindings: true
		evolveIncompatibleCollections: true
	endpoint:
		connector:
			image: ghcr.io/estuary/source-kafka:v1
			config:
				bootstrap_servers: broker-1.example.com:9092,broker-2.example.com:9092
				tls: system_certificates
				credentials:
					auth_type: user_password
					mechanism: SCRAM-SHA-512
					username: flow_capture
					password_sops: ENC[AES256_GCM,data:abc,type:str]
				schema_registry:
					schema_registry_type: confluent_schema_registry
					endpoint: https://psrc-12345.us-east-2.aws.confluent.cloud
					username: registry-key
					password_sops: ENC[AES256_GCM,data:def,type:str]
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
			target: acmeCo/kafka/orders
			backfill: 1
		- resource:
				_meta:
					path: [payments]
				topic: payments
			target: acmeCo/kafka/payments
	shards:
		flags:
			enable-runtime-v2: "true"
	expectPubId: "11:22:33:44:55:66:77:88"
`

// kafkaCaptureJSONOnlyLive is a Kafka capture of an Amazon MSK cluster without a schema registry.
const kafkaCaptureJSONOnlyLive string = `
	endpoint:
		connector:
			image: ghcr.io/estuary/source-kafka:v1
			config:
				bootstrap_servers: b-1.acme.abc123.c2.kafka.us-east-1.amazonaws.com:9098
				tls: system_certificates
				credentials:
					auth_type: AWS
					aws_access_key_id: AKIAIOSFODNN7EXAMPLE
					aws_secret_access_key_sops: ENC[AES256_GCM,data:abc,type:str]
					region: us-east-1
				schema_registry:
					schema_registry_type: no_schema_registry
					enable_json_only: true
				sops:
					mac: ENC[AES256_GCM,data:ghi,type:str]
					encrypted_suffix: _sops
					version: 3.9.1
	bindings:
		- resource:
				_meta:
					path: [clicks]
				topic: clicks
			target: acmeCo/kafka/clicks
`

func kafkaCaptureSpec(discovers bool, config kafka.Config, topics ...string) builder.CaptureSpec[kafka.Config, kafka.Resource] {
	var spec builder.CaptureSpec[kafka.Config, kafka.Resource] = builder.CaptureSpec[kafka.Config, kafka.Resource]{
		Endpoint: endpoint.ConnectorSpec[kafka.Config]{Connector: endpoint.Connector[kafka.Config]{Image: kafka.Image, Config: config}},
	}

	if discovers {
		spec.AutoDiscover = &capture.AutoDiscover{AddNewBindings: true, EvolveIncompatibleCollections: true}
	}

	for _, topic := range topics {
		spec.Bindings = append(spec.Bindings, capture.Binding[kafka.Resource]{Resource: kafka.Resource{Topic: topic}, Target: "acmeCo/kafka/" + topic})
	}

	return spec
}

func TestKafkaSamplesRoundTrip(test *testing.T) {
	resourcetest.AssertCaptureSamplesRoundTrip[kafka.Config, kafka.Resource](test, connector, "../../catalog/capture/kafka/testdata")
}

func TestKafkaCaptureImportPlansNoChanges(test *testing.T) {
	var jsonOnly bool = true

	var config kafka.Config = kafka.Config{
		Connection:  commonkafka.Connection{BootstrapServers: "broker-1.example.com:9092,broker-2.example.com:9092", TLS: commonkafka.TLSSystemCertificates},
		Credentials: kafka.Credentials{AuthType: commonkafka.AuthTypeUserPassword, SASL: commonkafka.SASL{Mechanism: commonkafka.SASLMechanismScramSHA512, Username: "flow_capture"}},
		SchemaRegistry: kafka.SchemaRegistry{
			Type:     kafka.SchemaRegistryTypeConfluent,
			Endpoint: "https://psrc-12345.us-east-2.aws.confluent.cloud",
			Username: "registry-key",
		},
	}

	entry := resourcetest.NewCapture[kafka.Config, kafka.Resource](test, New, connector, kafkaCaptureLive)

	var state tftypes.Value = entry.ImportState(test, "acmeCo/events/source-kafka", false)

	entry.AssertPlansNoChanges(test, "acmeCo/events", kafkaCaptureSpec(true, config), state)
	entry.AssertAppliesWithoutPublishing(test, "acmeCo/events", kafkaCaptureSpec(true, config, "orders", "payments"), state)

	var mskConfig kafka.Config = kafka.Config{
		Connection:     commonkafka.Connection{BootstrapServers: "b-1.acme.abc123.c2.kafka.us-east-1.amazonaws.com:9098", TLS: commonkafka.TLSSystemCertificates},
		Credentials:    kafka.Credentials{AuthType: kafka.AuthTypeAWS, AWSAccessKeyID: "AKIAIOSFODNN7EXAMPLE", Region: "us-east-1"},
		SchemaRegistry: kafka.SchemaRegistry{Type: kafka.SchemaRegistryTypeNone, EnableJSONOnly: &jsonOnly},
	}

	msk := resourcetest.NewCapture[kafka.Config, kafka.Resource](test, New, connector, kafkaCaptureJSONOnlyLive)

	state = msk.ImportState(test, "acmeCo/events/source-kafka", false)

	msk.AssertPlansNoChanges(test, "acmeCo/events", kafkaCaptureSpec(false, mskConfig), state)
	msk.AssertAppliesWithoutPublishing(test, "acmeCo/events", kafkaCaptureSpec(false, mskConfig, "clicks"), state)
}

func TestKafkaSecretsAreWriteOnly(test *testing.T) {
	entry := resourcetest.NewCapture[kafka.Config, kafka.Resource](test, New, connector, "")

	entry.AssertWriteOnly(test, "events", kafkaCaptureSpec(false, kafka.Config{
		Connection: commonkafka.Connection{BootstrapServers: "broker-1.example.com:9092"},
		Credentials: kafka.Credentials{
			AuthType:           commonkafka.AuthTypeUserPassword,
			SASL:               commonkafka.SASL{Mechanism: commonkafka.SASLMechanismPlain, Username: "flow_capture", Password: "<secret>"},
			AWSAccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
			AWSSecretAccessKey: "<aws-secret>",
		},
		SchemaRegistry: kafka.SchemaRegistry{Type: kafka.SchemaRegistryTypeConfluent, Endpoint: "https://registry.example.com", Username: "registry-key", Password: "<registry-secret>"},
	}),
		resourcetest.ConfigPath("credentials", "password"),
		resourcetest.ConfigPath("credentials", "aws_secret_access_key"),
		resourcetest.ConfigPath("schema_registry", "password"),
	)
}
