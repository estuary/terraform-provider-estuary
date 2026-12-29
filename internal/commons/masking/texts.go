package masking

// VisitTexts calls visit with each text nested in value and its key, the items of a list having the key of the list.
func VisitTexts(value any, visit func(key string, text string)) {
	visitTexts("", value, visit)
}

func visitTexts(key string, value any, visit func(key string, text string)) {
	switch typed := value.(type) {
	case map[string]any:
		for nestedKey, nested := range typed {
			visitTexts(nestedKey, nested, visit)
		}
	case []any:
		for _, item := range typed {
			visitTexts(key, item, visit)
		}
	case string:
		visit(key, typed)
	}
}
