package masking

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"gopkg.in/yaml.v3"
)

// privateKey is a multiline secret.
const privateKey string = "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEAsecretbody\nmoresecretline\n-----END RSA PRIVATE KEY-----\n"

// secretSamples are secrets YAML and JSON don't write raw: multiline, quoted or escaped.
var secretSamples = []string{privateKey, "it's: secret", "tab\there", `pa"ss\word`, "<api-token>"}

func TestText(test *testing.T) {
	var masked string = Text("auth failed for hunter2 at host", secretPatterns([]string{"hunter2", ""}))

	if masked != "auth failed for *** at host" {
		test.Errorf("masked = %q", masked)
	}
}

func TestTextMasksEncodedSecrets(test *testing.T) {
	for _, secret := range secretSamples {
		content, err := yaml.Marshal(map[string]any{"config": map[string]any{"value": secret}})

		if err != nil {
			test.Fatal(err)
		}

		encoded, err := json.Marshal(map[string]any{"value": secret})

		if err != nil {
			test.Fatal(err)
		}

		for _, text := range []string{string(content), string(encoded)} {
			var masked string = Text(text, secretPatterns([]string{secret}))

			if leaked := leakedPart(masked, secret); leaked != "" {
				test.Errorf("masked %q still holds %q", masked, leaked)
			}
		}
	}
}

// urlSecrets are secrets URLs and JSON escape: reserved and HTML characters, spaces, non-ASCII and non-BMP characters.
var urlSecrets = []string{`p@ss"w0rd/secret`, `p<"x&y>`, "two words+plus", "pässwörd", "🔑key:with;semi=colon"}

// secretEncodings returns secret as each encoder flowctl, the control plane and connectors may write it, by encoding name.
func secretEncodings(secret string) map[string]string {
	var plainJSON bytes.Buffer
	var encoder *json.Encoder = json.NewEncoder(&plainJSON)
	var lowerPercent strings.Builder
	var asciiJSON strings.Builder

	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(secret)

	htmlJSON, _ := json.Marshal(secret)

	for _, octet := range []byte(secret) {
		fmt.Fprintf(&lowerPercent, "%%%02x", octet)
	}

	for _, unit := range utf16.Encode([]rune(secret)) {
		fmt.Fprintf(&asciiJSON, `\u%04X`, unit)
	}

	var userInfo string = (&url.URL{Scheme: "postgres", User: url.UserPassword("flow", secret), Host: "123.4.567.89"}).String()
	var plainQuoted string = strings.TrimSuffix(plainJSON.String(), "\n")

	return map[string]string{
		"raw":               secret,
		"Go JSON":           string(htmlJSON[1 : len(htmlJSON)-1]),
		"JSON without HTML": plainQuoted[1 : len(plainQuoted)-1],
		"JSON \\u escapes":  asciiJSON.String(),
		"URL user info":     strings.TrimSuffix(strings.TrimPrefix(userInfo, "postgres://flow:"), "@123.4.567.89"),
		"URL query":         url.QueryEscape(secret),
		"URL path":          url.PathEscape(secret),
		"lowercase percent": lowerPercent.String(),
	}
}

func TestTextMasksURLAndJSONEncodedSecrets(test *testing.T) {
	for _, secret := range urlSecrets {
		for name, encoded := range secretEncodings(secret) {
			var text string = "auth failed for [" + encoded + "] at host"

			if masked := Text(text, secretPatterns([]string{secret})); masked != "auth failed for [***] at host" {
				test.Errorf("%s of %q: masked = %q, want only the secret masked", name, secret, masked)
			}
		}
	}
}

// repeatedlyEncodedSecrets are secrets whose escapes multiply when a JSON document is quoted in another.
var repeatedlyEncodedSecrets = []string{`p@ss"w0rd\secret`, "tab\there", "p<x&y>", privateKey, `{"private_key":"-----BEGIN PRIVATE KEY-----\nMIIEsecretbody\n"}`}

func TestTextMasksRepeatedlyEncodedSecrets(test *testing.T) {
	for _, secret := range repeatedlyEncodedSecrets {
		var text string = secret

		for level := range 4 {
			content, err := json.Marshal(map[string]any{"error": text})

			if err != nil {
				test.Fatal(err)
			}

			text = string(content)

			if masked := Text(text, secretPatterns([]string{secret})); strings.Count(masked, mask) != 1 || len(masked) > len(text)-len(secret)+len(mask) {
				test.Errorf("%q encoded %d times: masked = %s, want the whole secret masked", secret, level+1, masked)
			}
		}
	}
}

func TestTextMasksSecretsNestedInJSON(test *testing.T) {
	const serviceAccount string = `{"type":"service_account","project_id":"acme","private_key_id":"0a1b2c","private_key":"-----BEGIN PRIVATE KEY-----\nMIIEsecretbody\n-----END PRIVATE KEY-----\n","keys":[{"client_secret":"nested one"}]}`

	expectations := map[string]string{
		"key MIIEsecretbody of acme":                      "key *** of acme",
		"key 0a1b2c of a service_account":                 "key *** of a service_account",
		"-----BEGIN PRIVATE KEY-----\nMIIEsecretbody\n":   "***\n***\n",
		`{"error":"-----BEGIN PRIVATE KEY-----\nMIIEse"}`: `{"error":"***\nMIIEse"}`,
		"refused nested one":                              "refused ***",
		"refused " + serviceAccount:                       "refused ***",
	}

	for text, want := range expectations {
		if masked := Text(text, secretPatterns([]string{serviceAccount})); masked != want {
			test.Errorf("masked = %q, want %q", masked, want)
		}
	}
}

func TestTextMasksLongerSecretsFirst(test *testing.T) {
	for _, secrets := range [][]string{{"abc", "abcdef"}, {"abcdef", "abc"}} {
		if masked := Text("token abcdef leaked, abc too", secretPatterns(secrets)); masked != "token *** leaked, *** too" {
			test.Errorf("secrets %q: masked = %q, want no part of the longer one left", secrets, masked)
		}
	}
}

func TestTextKeepsOtherText(test *testing.T) {
	var text string = "ABC abd %61%62 a+b a\\u0062 hunter"

	if masked := Text(text, secretPatterns([]string{"abc", "hunter2"})); masked != text {
		test.Errorf("masked = %q, want text without the secrets kept", masked)
	}
}

func TestTextKeepsShortLines(test *testing.T) {
	var masked string = Text("a key, b value", secretPatterns([]string{"a\nb\nlonger line"}))

	if masked != "a key, b value" {
		test.Errorf("masked = %q, want the short lines of the secret kept", masked)
	}
}

func TestSecretPatternsCompileEachPartOnce(test *testing.T) {
	var patterns []*regexp.Regexp = secretPatterns([]string{"abcd", "wxyz", "abcd", "id\nabcd\n"})

	if len(patterns) != 3 {
		test.Errorf("patterns = %v, want one per distinct secret or line: the multiline secret, abcd and wxyz", patterns)
	}
}

func TestMaskedDocument(test *testing.T) {
	var document map[string]any = map[string]any{
		"endpoint": map[string]any{
			"config": map[string]any{
				"address":  "mongodb://host:27017",
				"password": "unlisted",
				"port":     27017,
				"networkTunnel": map[string]any{
					"sshForwarding": map[string]any{"privateKey": privateKey},
				},
				"note":    "uses hunter2 inside",
				"secrets": []any{"hunter2"},
			},
		},
	}
	var want map[string]any = map[string]any{
		"endpoint": map[string]any{
			"config": map[string]any{
				"address":  "mongodb://host:27017",
				"password": "***",
				"port":     27017,
				"networkTunnel": map[string]any{
					"sshForwarding": map[string]any{"privateKey": "***"},
				},
				"note":    "uses *** inside",
				"secrets": []any{"***"},
			},
		},
	}

	if masked := maskedDocument(document, secretPatterns([]string{"hunter2"})); !reflect.DeepEqual(masked, want) {
		test.Errorf("masked = %v, want %v", masked, want)
	}

	if utils.Lookup(document, "endpoint", "config")["password"] != "unlisted" {
		test.Error("maskedDocument changed the document it masks")
	}
}

// leakedPart returns the part of secret, or of its individually masked lines, still in text, empty when none.
func leakedPart(text string, secret string) string {
	for _, part := range append([]string{secret}, strings.Split(secret, "\n")...) {
		if len(strings.TrimSpace(part)) >= 4 && strings.Contains(text, strings.TrimSpace(part)) {
			return part
		}
	}

	return ""
}
