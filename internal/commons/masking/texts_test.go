package masking

import (
	"slices"
	"testing"
)

func TestVisitTexts(test *testing.T) {
	var visited []string
	var document map[string]any = map[string]any{
		"address": "db",
		"port":    5432,
		"tunnel":  map[string]any{"key": "nested"},
		"hosts":   []any{"first", map[string]any{"name": "second"}, true, nil},
	}

	VisitTexts(document, func(key string, text string) {
		visited = append(visited, key+"="+text)
	})

	slices.Sort(visited)

	if want := []string{"address=db", "hosts=first", "key=nested", "name=second"}; !slices.Equal(visited, want) {
		test.Errorf("visited = %v, want %v", visited, want)
	}
}
