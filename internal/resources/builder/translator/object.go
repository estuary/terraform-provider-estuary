package translator

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"gopkg.in/yaml.v3"
)

// HashSuffix names the computed attribute holding the salted hash of each write-only secret.
const HashSuffix string = "_hash"

type child struct {
	field     field
	converter node
}

// Object handles a spec struct, mapping each YAML key to an attribute.
type Object struct {
	structType reflect.Type
	children   []child
}

// NewObject builds the node tree of a spec struct from its YAML tags.
func NewObject(structType reflect.Type) (*Object, error) {
	var object *Object = &Object{structType: structType}
	var attributes []string

	mapped, err := fields(structType)

	if err != nil {
		return nil, err
	}

	for _, field := range mapped {
		converter, err := newNode(field.kind)

		if err != nil {
			return nil, fmt.Errorf("%s: %w", field.key, err)
		}

		object.children = append(object.children, child{
			field:     field,
			converter: converter,
		})

		attributes = append(attributes, field.attribute)
	}

	for _, child := range object.children {
		if child.field.writeOnly && slices.Contains(attributes, child.field.attribute+HashSuffix) {
			return nil, fmt.Errorf("%s: attribute %s is the hash of the write-only %s", structType, child.field.attribute+HashSuffix, child.field.attribute)
		}
	}

	return object, nil
}

// SpecValue converts a Terraform value into its YAML value, ignoring attributes outside the struct.
func (object *Object) SpecValue(value tftypes.Value) (any, error) {
	if value.IsNull() {
		return nil, nil
	}

	if !value.IsKnown() {
		return nil, errors.New("value is not known yet")
	}

	return object.specValue(value)
}

// TerraformValue converts a YAML value into its Terraform value, leaving out fields valueType doesn't hold.
func (object *Object) TerraformValue(value any, valueType tftypes.Type) (tftypes.Value, error) {
	return toTerraformValue(object, value, valueType)
}

// Attributes returns the struct attributes, adding a computed hash beside each write-only one so plans show changes.
func (object *Object) Attributes() map[string]schema.Attribute {
	var built map[string]schema.Attribute = make(map[string]schema.Attribute, len(object.children))

	for _, child := range object.children {
		var attribute schema.Attribute = child.converter.attribute(child.field)

		built[child.field.attribute] = attribute

		if attribute.IsWriteOnly() {
			built[child.field.attribute+HashSuffix] = schema.StringAttribute{
				Description: "Salted hash of " + child.field.attribute + ", detecting its changes without storing it.",
				Computed:    true,
				Sensitive:   true,
			}
		}
	}

	return built
}

func (object *Object) attribute(field field) schema.Attribute {
	var validators []validator.Object

	if reflect.PointerTo(object.structType).Implements(reflect.TypeFor[catalog.Validator]()) {
		validators = append(validators, specValidator{object: object})
	}

	return schema.SingleNestedAttribute{
		Description: field.description,
		Required:    !field.optional,
		Optional:    field.optional,
		Attributes:  object.Attributes(),
		Validators:  validators,
	}
}

func (object *Object) specValue(value tftypes.Value) (any, error) {
	var attributes map[string]tftypes.Value
	var converted map[string]any = map[string]any{}

	if err := value.As(&attributes); err != nil {
		return nil, err
	}

	for _, child := range object.children {
		specValue, err := toSpecValue(child.converter, attributes[child.field.attribute])

		if err != nil {
			return nil, fmt.Errorf("%s: %w", child.field.attribute, err)
		}

		if specValue != nil {
			converted[child.field.key] = specValue
		}
	}

	return converted, nil
}

func (object *Object) terraformValue(value any, valueType tftypes.Type) (tftypes.Value, error) {
	var attributes map[string]tftypes.Value = make(map[string]tftypes.Value, len(object.children))

	values, isObject := value.(map[string]any)
	objectType, isObjectType := valueType.(tftypes.Object)

	if !isObject || !isObjectType {
		return tftypes.Value{}, fmt.Errorf("expected an object, got %T", value)
	}

	for _, child := range object.children {
		attributeType, inSchema := objectType.AttributeTypes[child.field.attribute]

		if !inSchema {
			continue
		}

		var childValue any = values[child.field.key]

		// A blank rule input is unset, as its rule reads it, so a blank live value plans no change against a
		// configuration that leaves the attribute out.
		if child.field.blankInput(childValue) {
			childValue = nil
		}

		converted, err := toTerraformValue(child.converter, childValue, attributeType)

		if err != nil {
			return tftypes.Value{}, fmt.Errorf("%s: %w", child.field.key, err)
		}

		attributes[child.field.attribute] = converted
	}

	for attribute, attributeType := range objectType.AttributeTypes {
		if _, found := attributes[attribute]; !found {
			attributes[attribute] = tftypes.NewValue(attributeType, nil)
		}
	}

	return tftypes.NewValue(valueType, attributes), nil
}

// specValidator rejects a configured object its spec struct's catalog.Validator rejects.
type specValidator struct {
	object *Object
}

func (specValidator) Description(context.Context) string {
	return "value must follow the connector rules across its attributes"
}

func (check specValidator) MarkdownDescription(ctx context.Context) string {
	return check.Description(ctx)
}

func (check specValidator) ValidateObject(ctx context.Context, validateReq validator.ObjectRequest, validateResp *validator.ObjectResponse) {
	value, err := validateReq.ConfigValue.ToTerraformValue(ctx)

	if err != nil || value.IsNull() || !value.IsKnown() {
		return
	}

	err = check.object.validate(value)

	if err != nil {
		validateResp.Diagnostics.AddError("Invalid configuration", pathText(validateReq.Path)+": "+err.Error())
	}
}

// validate rejects a blank optional input, then decodes value into the spec struct and runs its catalog.Validator. It
// reads unknown attributes as null, and skips the rules while an attribute they read, tagged validate:"input", is unknown.
func (object *Object) validate(value tftypes.Value) error {
	var attributes map[string]tftypes.Value
	var decoded reflect.Value = reflect.New(object.structType)

	if err := value.As(&attributes); err != nil {
		return err
	}

	for _, child := range object.children {
		var attribute tftypes.Value = attributes[child.field.attribute]
		var text string

		// The rule reads a blank input as unset, so publishing one would leave state and the live spec apart.
		if attribute.IsKnown() && !attribute.IsNull() && attribute.As(&text) == nil && child.field.blankInput(text) {
			return fmt.Errorf("%s is empty or blank, which the connector reads as unset. Leave it out instead", child.field.attribute)
		}
	}

	for _, child := range object.children {
		var attribute tftypes.Value = attributes[child.field.attribute]

		if attribute.IsFullyKnown() {
			continue
		}

		if child.field.validateInput {
			return nil
		}

		attributes[child.field.attribute] = tftypes.NewValue(attribute.Type(), nil)
	}

	specValue, err := object.specValue(tftypes.NewValue(value.Type(), attributes))

	if err != nil {
		return err
	}

	content, err := yaml.Marshal(specValue)

	if err != nil {
		return err
	}

	if err := yaml.Unmarshal(content, decoded.Interface()); err != nil {
		return err
	}

	return decoded.Interface().(catalog.Validator).Validate()
}
