package graphql

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// replyTypes is the type each operation decodes its reply data into, nil for a reply it ignores.
var replyTypes map[string]reflect.Type = map[string]reflect.Type{
	liveSpecsOperation.name:         reflect.TypeFor[liveSpecsData](),
	connectorSpecOperation.name:     reflect.TypeFor[connectorSpecData](),
	createDraftOperation.name:       reflect.TypeFor[createDraftData](),
	stageDraftSpecsOperation.name:   nil,
	draftSpecsOperation.name:        reflect.TypeFor[draftSpecsData](),
	deleteDraftOperation.name:       nil,
	createPublicationOperation.name: reflect.TypeFor[createPublicationData](),
	publicationOperation.name:       reflect.TypeFor[publicationData](),
	createDiscoverOperation.name:    reflect.TypeFor[createDiscoverData](),
	discoverOperation.name:          reflect.TypeFor[discoverData](),
}

// conditionArguments are the arguments of @include and @skip.
var conditionArguments map[string]inputField = map[string]inputField{
	"if": {reference: typeReference{name: "Boolean", wrapped: "Boolean", required: true}, required: true},
}

// contract collects how operations and reply types break a schema.
type contract struct {
	schema     schema
	variables  map[string]typeReference
	used       map[string]bool
	violations []string
}

func (contract *contract) violate(format string, arguments ...any) {
	contract.violations = append(contract.violations, fmt.Sprintf(format, arguments...))
}

// jsonFields returns the type of each field of a struct by its JSON name.
func jsonFields(structure reflect.Type) map[string]reflect.Type {
	var fields map[string]reflect.Type = map[string]reflect.Type{}

	for index := range structure.NumField() {
		name, _, _ := strings.Cut(structure.Field(index).Tag.Get("json"), ",")

		fields[name] = structure.Field(index).Type
	}

	return fields
}

// scalarType returns the type decoding a scalar or enum of the schema.
func scalarType(name string) reflect.Type {
	switch name {
	case "Boolean":
		return reflect.TypeFor[bool]()
	case "JSON":
		return reflect.TypeFor[json.RawMessage]()
	}

	return reflect.TypeFor[string]()
}

// checkValue checks the value of an argument or input field against its type.
func (contract *contract) checkValue(path string, value argumentValue, field inputField) {
	if value.fields != nil {
		var expected map[string]inputField = map[string]inputField{}

		for name, inputField := range contract.schema.types[field.reference.name].fields {
			expected[name] = inputField.result
		}

		contract.checkValues(path, value.fields, expected)

		return
	}

	if value.variable == "" {
		return
	}

	declared, isDeclared := contract.variables[value.variable]

	contract.used[value.variable] = true

	if !isDeclared || declared.wrapped != field.reference.wrapped || field.required && !declared.required {
		contract.violate("%s takes %s, not $%s of type %s", path, field.reference, value.variable, declared)
	}
}

func (contract *contract) checkValues(path string, values map[string]argumentValue, expected map[string]inputField) {
	for name, value := range values {
		field, exists := expected[name]

		if !exists {
			contract.violate("%s has no argument %s", path, name)

			continue
		}

		contract.checkValue(path+"."+name, value, field)
	}

	for name, field := range expected {
		if _, given := values[name]; field.required && !given {
			contract.violate("%s requires the argument %s", path, name)
		}
	}
}

// checkLeaf checks the type decoding a field without selections, whose schema type must have no fields.
func (contract *contract) checkLeaf(path string, reference typeReference, reply reflect.Type) {
	if len(contract.schema.types[reference.name].fields) > 0 {
		contract.violate("%s selects no field of %s", path, reference)

		return
	}

	if reply == nil {
		return
	}

	if reply.Kind() == reflect.Pointer {
		reply = reply.Elem()
	}

	if want := scalarType(reference.name); reply != want {
		contract.violate("%s is %s, decoded into %s instead of %s", path, reference, reply, want)
	}
}

// replyObject returns the struct decoding a field of type reference, whose lists decode into slices.
func (contract *contract) replyObject(path string, reference typeReference, reply reflect.Type) reflect.Type {
	var isList bool = strings.HasPrefix(reference.wrapped, "[")

	if reply == nil {
		return nil
	}

	if isList != (reply.Kind() == reflect.Slice) {
		contract.violate("%s is %s, decoded into %s", path, reference, reply)

		return nil
	}

	if isList || reply.Kind() == reflect.Pointer {
		return reply.Elem()
	}

	return reply
}

// checkSelections checks the fields selected on typeName, and that reply decodes exactly them when it isn't nil.
func (contract *contract) checkSelections(path string, typeName string, selections []selection, reply reflect.Type) {
	var replyFields map[string]reflect.Type = map[string]reflect.Type{}

	if reply != nil {
		replyFields = jsonFields(reply)
	}

	for _, selected := range selections {
		var fieldPath string = path + "." + selected.name

		field, exists := contract.schema.types[typeName].fields[selected.name]
		replyField, decoded := replyFields[selected.name]

		delete(replyFields, selected.name)

		if !exists {
			contract.violate("%s has no field %s", typeName, selected.name)

			continue
		}

		if field.deprecated {
			contract.violate("%s is deprecated", fieldPath)
		}

		if reply != nil && !decoded {
			contract.violate("%s is selected but not decoded", fieldPath)
		}

		contract.checkValues(fieldPath, selected.arguments, field.arguments)

		for directive, arguments := range selected.directives {
			contract.checkValues(fieldPath+" @"+directive, arguments, conditionArguments)
		}

		if len(selected.selections) == 0 {
			contract.checkLeaf(fieldPath, field.result.reference, replyField)

			continue
		}

		contract.checkSelections(fieldPath, field.result.reference.name, selected.selections, contract.replyObject(fieldPath, field.result.reference, replyField))
	}

	for name := range replyFields {
		contract.violate("%s.%s is decoded but not selected", path, name)
	}
}

// operationViolations returns how an operation document and the type of its reply break the schema.
func operationViolations(schema schema, document string, reply reflect.Type) []string {
	var operation parsedOperation = parseOperation(document)
	var checked *contract = &contract{schema: schema, variables: operation.variables, used: map[string]bool{}}

	checked.checkSelections(operation.name, schema.roots[operation.kind], operation.selections, reply)

	for name := range operation.variables {
		if !checked.used[name] {
			checked.violate("$%s is unused", name)
		}
	}

	slices.Sort(checked.violations)

	return checked.violations
}

func readSchema(test *testing.T) schema {
	test.Helper()

	document, err := os.ReadFile(filepath.Join("testdata", "schema.graphql"))

	if err != nil {
		test.Fatal(err)
	}

	return parseSchema(string(document))
}

func TestOperationsMatchTheSchema(test *testing.T) {
	var schema schema = readSchema(test)

	entries, err := operationFiles.ReadDir("operations")

	if err != nil || len(entries) != len(replyTypes) {
		test.Errorf("%d operation files (%v), want one for each of %v", len(entries), err, slices.Sorted(maps.Keys(replyTypes)))
	}

	for name, reply := range replyTypes {
		document, err := operationFiles.ReadFile(operationDirectory + name + operationExtension)

		if err != nil {
			test.Error(err)

			continue
		}

		if declared := parseOperation(string(document)).name; declared != name {
			test.Errorf("%s declares the operation %s, want its file name", name, declared)
		}

		for _, violation := range operationViolations(schema, string(document), reply) {
			test.Errorf("%s: %s", name, violation)
		}
	}
}

func TestDraftSpecsMatchTheirInput(test *testing.T) {
	var input map[string]schemaField = readSchema(test).types["DraftSpecInput"].fields
	var sent map[string]reflect.Type = jsonFields(reflect.TypeFor[draftSpec]())

	for name := range sent {
		if _, exists := input[name]; !exists {
			test.Errorf("DraftSpecInput has no field %s", name)
		}
	}

	for name, field := range input {
		if _, isSent := sent[name]; field.result.required && !isSent {
			test.Errorf("DraftSpecInput requires %s, which draftSpec doesn't send", name)
		}
	}
}

func TestEnumValuesMatchTheSchema(test *testing.T) {
	var schema schema = readSchema(test)

	expectations := map[string][]string{
		"CatalogType":    {captureType, collectionType, materializationType},
		"StatusType":     {publicationJob.queued, publicationJob.success, conflictStatus},
		"DiscoverStatus": {discoveryJob.queued, discoveryJob.success},
	}

	for enum, used := range expectations {
		for _, value := range used {
			if !slices.Contains(schema.types[enum].values, value) {
				test.Errorf("%s has no value %s, only %v", enum, value, schema.types[enum].values)
			}
		}
	}
}

func TestOperationViolations(test *testing.T) {
	type reply struct {
		Entry *struct {
			Name string `json:"name"`
		} `json:"entry"`
	}

	var schema schema = parseSchema(`
		"""Has a "quoted" word and { braces."""
		type Entry { name: String! old: String @deprecated(reason: "Use name.") tags(first: Int = 10): [Entry!]! }
		enum Kind { ONE "described" TWO }
		input Filter { name: String! kind: Kind }
		type Query { entry(id: Id!, filter: Filter): Entry }
		schema { query: Query }
	`)

	expectations := map[string]struct {
		document string
		want     []string
	}{
		"valid":              {`query Q($id: Id!, $name: String!) { entry(id: $id, filter: { name: $name }) { name } }`, nil},
		"unknown field":      {`query Q($id: Id!) { entry(id: $id) { name title } }`, []string{"Entry has no field title"}},
		"deprecated field":   {`query Q($id: Id!) { entry(id: $id) { name old } }`, []string{"Q.entry.old is deprecated", "Q.entry.old is selected but not decoded"}},
		"missing argument":   {`query Q { entry { name } }`, []string{"Q.entry requires the argument id"}},
		"unknown argument":   {`query Q($id: Id!) { entry(id: $id, key: 1) { name } }`, []string{"Q.entry has no argument key"}},
		"nullable variable":  {`query Q($id: Id) { entry(id: $id) { name } }`, []string{"Q.entry.id takes Id!, not $id of type Id"}},
		"input field":        {`query Q($id: Id!) { entry(id: $id, filter: { kind: ONE }) { name } }`, []string{"Q.entry.filter requires the argument name"}},
		"directive":          {`query Q($id: Id!, $if: String!) { entry(id: $id) { name @include(if: $if) } }`, []string{"Q.entry.name @include.if takes Boolean!, not $if of type String!"}},
		"unused variable":    {`query Q($id: Id!, $name: String) { entry(id: $id) { name } }`, []string{"$name is unused"}},
		"no selection":       {`query Q($id: Id!) { entry(id: $id) }`, []string{"Q.entry selects no field of Entry"}},
		"undecoded elements": {`query Q($id: Id!) { entry(id: $id) { tags { name } } }`, []string{"Q.entry.name is decoded but not selected", "Q.entry.tags is selected but not decoded"}},
	}

	for name, expected := range expectations {
		if got := operationViolations(schema, expected.document, reflect.TypeFor[reply]()); !slices.Equal(got, expected.want) {
			test.Errorf("%s: violations = %q, want %q", name, got, expected.want)
		}
	}
}
