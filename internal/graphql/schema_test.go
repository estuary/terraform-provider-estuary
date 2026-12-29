package graphql

import (
	"fmt"
	"regexp"
	"strings"
)

// graphqlToken matches a token of a GraphQL document. Commas and whitespace separate tokens.
var graphqlToken *regexp.Regexp = regexp.MustCompile(`"""(?s:(?:\\"""|.)*?)"""|"(?:\\.|[^"\\\n])*"|#[^\n]*|\.\.\.|[A-Za-z_]\w*|-?\d[\w.+-]*|[!$():=@\[\]{}|&]`)

// typeReference is the type of a field, argument or variable.
type typeReference struct {
	name     string
	wrapped  string
	required bool
}

// inputField is an argument or input field, required unless nullable or defaulted.
type inputField struct {
	reference typeReference
	required  bool
}

type schemaField struct {
	arguments  map[string]inputField
	result     inputField
	deprecated bool
}

// schemaType is a type of the schema, with its fields or its enum values.
type schemaType struct {
	fields map[string]schemaField
	values []string
}

// schema holds the types of a GraphQL schema by name, and its root type of each operation kind.
type schema struct {
	types map[string]schemaType
	roots map[string]string
}

// argumentValue is a variable, an input object, or a literal when both are empty.
type argumentValue struct {
	variable string
	fields   map[string]argumentValue
}

type selection struct {
	name       string
	arguments  map[string]argumentValue
	directives map[string]map[string]argumentValue
	selections []selection
}

// parsedOperation is an operation document.
type parsedOperation struct {
	kind       string
	name       string
	variables  map[string]typeReference
	selections []selection
}

// tokenReader reads the tokens of a GraphQL document in order, panicking on one the document can't hold there.
type tokenReader struct {
	tokens   []string
	position int
}

func newTokenReader(document string) *tokenReader {
	var reader *tokenReader = &tokenReader{}

	for _, token := range graphqlToken.FindAllString(document, -1) {
		if !strings.HasPrefix(token, "#") {
			reader.tokens = append(reader.tokens, token)
		}
	}

	return reader
}

func (reader *tokenReader) done() bool {
	return reader.position >= len(reader.tokens)
}

func (reader *tokenReader) peek() string {
	if reader.done() {
		return ""
	}

	return reader.tokens[reader.position]
}

func (reader *tokenReader) next() string {
	if reader.done() {
		panic("unexpected end of the document")
	}

	reader.position++

	return reader.tokens[reader.position-1]
}

// accept skips the next token if it is token, reporting whether it was.
func (reader *tokenReader) accept(token string) bool {
	if reader.peek() != token {
		return false
	}

	reader.position++

	return true
}

func (reader *tokenReader) expect(token string) {
	if found := reader.next(); found != token {
		panic(fmt.Sprintf("found %q at token %d, want %q", found, reader.position, token))
	}
}

func (reader *tokenReader) skipDescription() {
	if strings.HasPrefix(reader.peek(), `"`) {
		reader.next()
	}
}

func (reader *tokenReader) value() argumentValue {
	switch token := reader.next(); token {
	case "$":
		return argumentValue{variable: reader.next()}
	case "{":
		return argumentValue{fields: reader.values("}")}
	case "[":
		for !reader.accept("]") {
			reader.value()
		}
	}

	return argumentValue{}
}

// values reads named values up to the closing token.
func (reader *tokenReader) values(closing string) map[string]argumentValue {
	var values map[string]argumentValue = map[string]argumentValue{}

	for !reader.accept(closing) {
		var name string = reader.next()

		reader.expect(":")

		values[name] = reader.value()
	}

	return values
}

// directives reads the arguments of each directive by its name.
func (reader *tokenReader) directives() map[string]map[string]argumentValue {
	var directives map[string]map[string]argumentValue = map[string]map[string]argumentValue{}

	for reader.accept("@") {
		var name string = reader.next()

		directives[name] = nil

		if reader.accept("(") {
			directives[name] = reader.values(")")
		}
	}

	return directives
}

func (reader *tokenReader) reference() typeReference {
	var reference typeReference

	if reader.accept("[") {
		var item typeReference = reader.reference()

		reader.expect("]")

		reference = typeReference{name: item.name, wrapped: "[" + item.String() + "]"}
	} else {
		reference.name = reader.next()
		reference.wrapped = reference.name
	}

	reference.required = reader.accept("!")

	return reference
}

// inputField reads the type and default value of an argument or input field, after its name.
func (reader *tokenReader) inputField() inputField {
	reader.expect(":")

	var reference typeReference = reader.reference()
	var field inputField = inputField{reference: reference, required: reference.required}

	if reader.accept("=") {
		reader.value()

		field.required = false
	}

	return field
}

func (reader *tokenReader) fields() map[string]schemaField {
	var fields map[string]schemaField = map[string]schemaField{}

	for !reader.accept("}") {
		var field schemaField = schemaField{arguments: map[string]inputField{}}

		reader.skipDescription()

		var name string = reader.next()

		for inArguments := reader.accept("("); inArguments && !reader.accept(")"); {
			reader.skipDescription()

			var argument string = reader.next()

			field.arguments[argument] = reader.inputField()

			reader.directives()
		}

		field.result = reader.inputField()
		_, field.deprecated = reader.directives()["deprecated"]
		fields[name] = field
	}

	return fields
}

func (reader *tokenReader) enumValues() []string {
	var values []string

	for !reader.accept("}") {
		reader.skipDescription()

		values = append(values, reader.next())

		reader.directives()
	}

	return values
}

func (reader *tokenReader) selections() []selection {
	var selections []selection

	for !reader.accept("}") {
		var selected selection = selection{name: reader.next()}

		if reader.accept("(") {
			selected.arguments = reader.values(")")
		}

		selected.directives = reader.directives()

		if reader.accept("{") {
			selected.selections = reader.selections()
		}

		selections = append(selections, selected)
	}

	return selections
}

// String returns the reference as GraphQL writes it.
func (reference typeReference) String() string {
	if reference.required {
		return reference.wrapped + "!"
	}

	return reference.wrapped
}

// parseSchema returns the object, input and enum types of a schema document.
func parseSchema(document string) schema {
	var reader *tokenReader = newTokenReader(document)
	var parsed schema = schema{types: map[string]schemaType{}, roots: map[string]string{}}

	for !reader.done() {
		switch keyword := reader.next(); keyword {
		case "type", "interface", "input", "enum":
			var name string = reader.next()

			for !reader.accept("{") {
				reader.next()
			}

			if keyword == "enum" {
				parsed.types[name] = schemaType{values: reader.enumValues()}
			} else {
				parsed.types[name] = schemaType{fields: reader.fields()}
			}
		case "schema":
			reader.expect("{")

			for kind, root := range reader.fields() {
				parsed.roots[kind] = root.result.reference.name
			}
		}
	}

	return parsed
}

// parseOperation returns the operation of a document holding a single one, without aliases or fragments.
func parseOperation(document string) parsedOperation {
	var reader *tokenReader = newTokenReader(document)
	var parsed parsedOperation = parsedOperation{kind: reader.next(), name: reader.next(), variables: map[string]typeReference{}}

	for inVariables := reader.accept("("); inVariables && !reader.accept(")"); {
		reader.expect("$")

		var name string = reader.next()

		parsed.variables[name] = reader.inputField().reference
	}

	reader.expect("{")

	parsed.selections = reader.selections()

	if !reader.done() {
		panic(fmt.Sprintf("unexpected %q after the operation", reader.peek()))
	}

	return parsed
}
