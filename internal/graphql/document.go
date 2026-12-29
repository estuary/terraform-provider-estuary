package graphql

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// decodeDocument decodes a JSON object, typing its numbers as YAML does.
func decodeDocument(content []byte) (map[string]any, error) {
	var document map[string]any
	var decoder *json.Decoder = json.NewDecoder(bytes.NewReader(content))

	decoder.UseNumber()

	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}

	for key, value := range document {
		document[key] = withYAMLNumbers(value)
	}

	return document, nil
}

func withYAMLNumbers(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			typed[key] = withYAMLNumbers(nested)
		}
	case []any:
		for index, item := range typed {
			typed[index] = withYAMLNumbers(item)
		}
	case json.Number:
		return yamlNumber(typed)
	}

	return value
}

func yamlNumber(number json.Number) any {
	if integer, err := strconv.Atoi(number.String()); err == nil {
		return integer
	}

	if unsigned, err := strconv.ParseUint(number.String(), 10, 64); err == nil {
		return unsigned
	}

	if decimal, err := number.Float64(); err == nil {
		return decimal
	}

	return number
}

// sameDocument reports whether two JSON objects hold the same content, whatever the order of their keys.
func sameDocument(left []byte, right []byte) bool {
	leftDocument, leftErr := decodeDocument(left)
	rightDocument, rightErr := decodeDocument(right)

	if leftErr != nil || rightErr != nil || leftDocument == nil || rightDocument == nil {
		return false
	}

	leftContent, leftErr := json.Marshal(leftDocument)
	rightContent, rightErr := json.Marshal(rightDocument)

	return leftErr == nil && rightErr == nil && bytes.Equal(leftContent, rightContent)
}

// isNull reports whether a raw JSON value is missing or null.
func isNull(content json.RawMessage) bool {
	return len(content) == 0 || string(content) == "null"
}
