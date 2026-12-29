package graphql

import (
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDecodeDocumentTypesValuesAsYAML(test *testing.T) {
	var content []byte = []byte(`{"integer":3,"negative":-4,"large":18446744073709551615,"decimal":1.5,"whole":1.0,"exponent":1e3,"text":"3","none":null,"list":[1,{"nested":2}]}`)
	var want map[string]any

	if err := yaml.Unmarshal(content, &want); err != nil {
		test.Fatal(err)
	}

	if document, err := decodeDocument(content); err != nil || !reflect.DeepEqual(document, want) {
		test.Errorf("document = %#v, %v, want %#v", document, err, want)
	}
}

func TestSameDocument(test *testing.T) {
	expectations := map[string]struct {
		left  string
		right string
		same  bool
	}{
		"other key order":     {`{"a":1,"b":{"c":2,"d":3}}`, `{"b":{"d":3,"c":2},"a":1}`, true},
		"other number format": {`{"a":1.0}`, `{"a":1}`, true},
		"other value":         {`{"a":1}`, `{"a":2}`, false},
		"other list order":    {`{"a":[1,2]}`, `{"a":[2,1]}`, false},
		"null":                {`null`, `null`, false},
		"missing":             {`{}`, ``, false},
	}

	for name, expected := range expectations {
		if same := sameDocument([]byte(expected.left), []byte(expected.right)); same != expected.same {
			test.Errorf("%s: sameDocument = %t, want %t", name, same, expected.same)
		}
	}
}
