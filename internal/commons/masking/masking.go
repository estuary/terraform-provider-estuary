package masking

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"gopkg.in/yaml.v3"
)

// mask replaces every secret masked in logs and errors.
const mask string = "***"

// minimumLineLength is the shortest multiline secret line masked on its own, so masking doesn't mangle other text.
const minimumLineLength int = 4

// escapePrefix matches the backslashes of an escape, which multiply when an encoded text is encoded again.
const escapePrefix string = `\\+`

// jsonEscapes are what JSON and YAML double-quoted strings write after a backslash to escape a character.
var jsonEscapes map[rune]string = map[rune]string{'"': `"`, '\\': `\`, '/': `/`, '\n': `n`, '\t': `t`, '\r': `r`, '\b': `b`, '\f': `f`}

// nestedSecrets returns the sensitive values of a secret that is a JSON document, such as a service account key.
func nestedSecrets(secret string) []string {
	var document any
	var nested []string

	if err := json.Unmarshal([]byte(secret), &document); err != nil {
		return nil
	}

	VisitTexts(document, func(key string, text string) {
		if catalog.IsSensitiveKey(key) {
			nested = append(nested, text)
		}
	})

	return nested
}

// secretPatterns returns a pattern per secret, sensitive value nested in one and line of a multiline one, longest
// first, matching any encoding.
func secretPatterns(secrets []string) []*regexp.Regexp {
	var parts []string
	var masked []string = slices.Clone(secrets)

	for _, secret := range secrets {
		masked = append(masked, nestedSecrets(secret)...)
	}

	for _, secret := range masked {
		if secret == "" {
			continue
		}

		parts = append(parts, secret)

		for _, line := range strings.Split(secret, "\n") {
			if line = strings.TrimSpace(line); len(line) >= minimumLineLength {
				parts = append(parts, line)
			}
		}
	}

	slices.SortFunc(parts, func(left string, right string) int {
		return cmp.Or(cmp.Compare(len(right), len(left)), strings.Compare(left, right))
	})

	var patterns []*regexp.Regexp

	for _, part := range slices.Compact(parts) {
		var pattern strings.Builder

		for _, character := range part {
			pattern.WriteString(characterPattern(character))
		}

		patterns = append(patterns, regexp.MustCompile(pattern.String()))
	}

	return patterns
}

// characterPattern matches a character raw, percent-encoded in either hex case, as a JSON \u or short escape encoded
// any number of times, doubled as a YAML single-quoted quote, or as + for a space in a query.
func characterPattern(character rune) string {
	var alternatives []string = []string{regexp.QuoteMeta(string(character))}
	var percent strings.Builder
	var unicode strings.Builder

	for _, octet := range []byte(string(character)) {
		fmt.Fprintf(&percent, "%%%02x", octet)
	}

	for _, unit := range utf16.Encode([]rune{character}) {
		fmt.Fprintf(&unicode, escapePrefix+"u%04x", unit)
	}

	alternatives = append(alternatives, "(?i:"+percent.String()+")", "(?i:"+unicode.String()+")")

	if escape, found := jsonEscapes[character]; found {
		alternatives = append(alternatives, escapePrefix+regexp.QuoteMeta(escape))
	}

	switch character {
	case '\'':
		alternatives = append(alternatives, "''")
	case ' ':
		alternatives = append(alternatives, `\+`)
	}

	return "(?:" + strings.Join(alternatives, "|") + ")"
}

// Text replaces every match of the secret patterns in text, see secretPatterns.
func Text(text string, patterns []*regexp.Regexp) string {
	for _, pattern := range patterns {
		text = pattern.ReplaceAllLiteralString(text, mask)
	}

	return text
}

// maskedDocument returns a copy of value with sensitive key values and secret pattern matches masked.
func maskedDocument(value any, patterns []*regexp.Regexp) any {
	switch typed := value.(type) {
	case map[string]any:
		var masked map[string]any = make(map[string]any, len(typed))

		for key, nested := range typed {
			if _, isString := nested.(string); isString && catalog.IsSensitiveKey(key) {
				masked[key] = mask
			} else {
				masked[key] = maskedDocument(nested, patterns)
			}
		}

		return masked
	case []any:
		var masked []any = make([]any, len(typed))

		for index, item := range typed {
			masked[index] = maskedDocument(item, patterns)
		}

		return masked
	case string:
		return Text(typed, patterns)
	}

	return value
}

// Spec returns YAML spec content masked for logs, or a placeholder when it doesn't parse.
func Spec(content []byte, patterns []*regexp.Regexp) string {
	var document any

	if err := yaml.Unmarshal(content, &document); err != nil {
		return "<unparsable spec>"
	}

	masked, err := yaml.Marshal(maskedDocument(document, patterns))

	if err != nil {
		return "<unparsable spec>"
	}

	return string(masked)
}

// ContextPatterns returns the patterns of the secrets ctx carries and of the additional ones.
func ContextPatterns(ctx context.Context, additional ...string) []*regexp.Regexp {
	return secretPatterns(slices.Concat(catalog.Secrets(ctx), additional))
}

// Context returns ctx masking its secrets and the additional ones in logs, along with their patterns.
func Context(ctx context.Context, additional ...string) (context.Context, []*regexp.Regexp) {
	var patterns []*regexp.Regexp = ContextPatterns(ctx, additional...)

	if len(patterns) == 0 {
		return ctx, nil
	}

	return tflog.MaskLogRegexes(ctx, patterns...), patterns
}
