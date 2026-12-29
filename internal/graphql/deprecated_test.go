package graphql

import (
	"reflect"
	"testing"
)

func TestUpdateDeprecated(test *testing.T) {
	expectations := map[string]struct {
		stored string
		want   string
	}{
		"deprecated names": {
			stored: `{"sourceCapture":"acmeCo/source","bindings":[{"fields":{"recommended":1,"include":{"id":{}}}}]}`,
			want:   `{"source":"acmeCo/source","bindings":[{"fields":{"recommended":1,"require":{"id":{}}}}]}`,
		},
		"omitted fields": {
			stored: `{"bindings":[{"source":"acmeCo/orders"}]}`,
			want:   `{"bindings":[{"source":"acmeCo/orders","fields":{"recommended":true}}]}`,
		},
		"current names": {
			stored: `{"source":{"capture":"acmeCo/source"},"bindings":[{"fields":{"recommended":true,"require":{"id":{}}}}]}`,
			want:   `{"source":{"capture":"acmeCo/source"},"bindings":[{"fields":{"recommended":true,"require":{"id":{}}}}]}`,
		},
	}

	for name, expected := range expectations {
		stored, storedErr := decodeDocument([]byte(expected.stored))
		want, wantErr := decodeDocument([]byte(expected.want))

		if storedErr != nil || wantErr != nil {
			test.Fatal(storedErr, wantErr)
		}

		if updateDeprecated(stored); !reflect.DeepEqual(stored, want) {
			test.Errorf("%s: spec = %v, want %v", name, stored, want)
		}
	}
}
