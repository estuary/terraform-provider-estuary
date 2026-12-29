package catalog_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
)

type taggedSpec struct {
	Password    string            `yaml:"password,omitempty"`
	ServerCA    string            `yaml:"ssl_server_ca" secret:"true"`
	SSLMode     *string           `yaml:"sslmode" enum:"disable,require"`
	Timeout     string            `yaml:"timeout" enum:",30s,Only Changes"`
	Credentials *struct{}         `yaml:"credentials"`
	Disabled    string            `yaml:"disabled" secret:"false"`
	Ports       int               `yaml:"ports" enum:"1,2"`
	Keys        []string          `yaml:"keys" secret:"true"`
	Labels      map[string]string `yaml:"labels"`
	Address     string            `yaml:"address" credentials:"forbidden"`
	Endpoint    string            `yaml:"endpoint" credentials:"password"`
	Misspelled  string            `yaml:"misspelled" credentials:"forbiden"`
	Hosts       []string          `yaml:"hosts" credentials:"forbidden"`
	Mode        string            `yaml:"mode,omitempty" backfill:"mode" description:"Backfill mode."`
	Counter     int               `yaml:"counter" backfill:"mode"`
	Delta       bool              `yaml:"delta_updates,omitempty" x-delta-updates:"true"`
	TokenURL    string            `yaml:"tokenUrl" secret:"false"`
	Merge       bool              `yaml:"merge,omitempty"`
	Append      string            `yaml:"append" x-delta-updates:"true"`
	Rule        bool              `yaml:"rule,omitempty" validate:"input"`
	Unread      string            `yaml:"unread" validate:"output"`
	Expiry      string            `yaml:"token_expires_at" secret:"false" write-only:"true"`
	Expiries    []string          `yaml:"expiries" write-only:"true"`
	Inlined     struct{}          `yaml:",inline"`
}

func TestDeltaUpdatesField(test *testing.T) {
	expectations := map[string]bool{
		"Delta":  true,
		"Merge":  false,
		"Append": false,
	}

	for name, want := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if got := catalog.DeltaUpdatesField(field); got != want {
			test.Errorf("%s: DeltaUpdatesField = %v, want %v", name, got, want)
		}
	}
}

func TestFieldOptions(test *testing.T) {
	expectations := map[string]struct {
		inline      bool
		omitEmpty   bool
		description string
		mode        bool
	}{
		"Mode":     {false, true, "Backfill mode.", true},
		"Counter":  {false, false, "", false},
		"Inlined":  {true, false, "", false},
		"Password": {false, true, "", false},
	}

	for name, expected := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if catalog.FieldInline(field) != expected.inline || catalog.FieldOmitEmpty(field) != expected.omitEmpty ||
			catalog.FieldDescription(field) != expected.description || catalog.BackfillModeField(field) != expected.mode {
			test.Errorf("%s: inline %v, omitempty %v, description %q, backfill mode %v, want %+v", name, catalog.FieldInline(field),
				catalog.FieldOmitEmpty(field), catalog.FieldDescription(field), catalog.BackfillModeField(field), expected)
		}
	}
}

func TestIsSensitiveKey(test *testing.T) {
	expectations := map[string]bool{
		"password":        true,
		"privateKey":      true,
		"ssl_client_key":  true,
		"api_key":         true,
		"sslmode":         false,
		"aws_access_key":  false,
		"ssl_server_cert": false,
	}

	for key, want := range expectations {
		if got := catalog.IsSensitiveKey(key); got != want {
			test.Errorf("%s: IsSensitiveKey = %v, want %v", key, got, want)
		}
	}
}

func TestSecretField(test *testing.T) {
	expectations := map[string]bool{
		"Password":    true,
		"ServerCA":    true,
		"SSLMode":     false,
		"Credentials": false,
		"Disabled":    false,
		"Keys":        false,
		"TokenURL":    false,
		"Expiry":      false,
	}

	for name, want := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if got := catalog.SecretField(field); got != want {
			test.Errorf("%s: SecretField = %v, want %v", name, got, want)
		}
	}
}

func TestWriteOnlyField(test *testing.T) {
	expectations := map[string]bool{
		"Password": true,
		"ServerCA": true,
		"Expiry":   true,
		"Expiries": false,
		"TokenURL": false,
		"SSLMode":  false,
	}

	for name, want := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if got := catalog.WriteOnlyField(field); got != want {
			test.Errorf("%s: WriteOnlyField = %v, want %v", name, got, want)
		}
	}
}

func TestEnumValues(test *testing.T) {
	expectations := map[string]struct {
		want  []string
		found bool
	}{
		"SSLMode":  {[]string{"disable", "require"}, true},
		"Timeout":  {[]string{"", "30s", "Only Changes"}, true},
		"Password": {nil, false},
	}

	for name, expected := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		values, found := catalog.EnumValues(field)

		if found != expected.found || !slices.Equal(values, expected.want) {
			test.Errorf("%s: EnumValues = %q, %v, want %q, %v", name, values, found, expected.want, expected.found)
		}
	}
}

func TestValidateTags(test *testing.T) {
	expectations := map[string]bool{
		"ServerCA":   true,
		"SSLMode":    true,
		"Labels":     true,
		"Ports":      false,
		"Keys":       false,
		"Address":    true,
		"Endpoint":   true,
		"Misspelled": false,
		"Hosts":      false,
		"Mode":       true,
		"Counter":    false,
		"Delta":      true,
		"Append":     false,
		"Rule":       true,
		"Unread":     false,
		"Expiry":     true,
		"Expiries":   false,
	}

	for name, valid := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if err := catalog.ValidateTags(field); (err == nil) != valid {
			test.Errorf("%s: ValidateTags = %v, want valid %v", name, err, valid)
		}
	}
}

func TestFieldCredentials(test *testing.T) {
	expectations := map[string]catalog.Credentials{
		"Address":  catalog.CredentialsForbidden,
		"Endpoint": catalog.CredentialsPassword,
		"Hosts":    catalog.CredentialsAllowed,
		"Password": catalog.CredentialsAllowed,
	}

	for name, want := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if got := catalog.FieldCredentials(field); got != want {
			test.Errorf("%s: FieldCredentials = %q, want %q", name, got, want)
		}
	}
}

func TestValidateInputField(test *testing.T) {
	expectations := map[string]bool{
		"Rule":    true,
		"Unread":  false,
		"Address": false,
	}

	for name, want := range expectations {
		field, _ := reflect.TypeOf(taggedSpec{}).FieldByName(name)

		if got := catalog.ValidateInputField(field); got != want {
			test.Errorf("%s: ValidateInputField = %v, want %v", name, got, want)
		}
	}
}
