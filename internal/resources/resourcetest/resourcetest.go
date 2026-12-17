// Package resourcetest drives the resource of a connector as Terraform does, over an in-memory backend holding its
// live spec. The tests of the resource packages import, plan and apply with it.
package resourcetest

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/materialization"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder/translator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"gopkg.in/yaml.v3"
)

// Tenant is the tenant the entries are configured under.
const Tenant string = "acmeCo/"

// Backend is an in-memory catalog.Backend: it serves Live as the live spec of every entry and keeps the last spec
// published in Published.
type Backend struct {
	Live      map[string]any
	Published map[string]any
}

// Entry is the resource of a connector under Tenant, whose specs are of type S.
type Entry[S any] struct {
	Backend  *Backend
	resource resource.Resource
	schema   schema.Schema
	value    func(name string, spec S) (tftypes.Value, error)
}

// ResourcePaths returns the table of each binding as its resource path.
func (backend *Backend) ResourcePaths(_ context.Context, _ string, _ string, spec catalog.MaterializationSpec) ([][]string, error) {
	var paths [][]string

	for _, binding := range catalog.Bindings(spec.(catalog.RawMaterialization)) {
		table, _ := catalog.BindingResource(binding)["table"].(string)

		paths = append(paths, []string{table})
	}

	return paths, nil
}

func (backend *Backend) PublishCapture(_ context.Context, _ string, _ string, spec catalog.CaptureSpec, _ []string, _ *catalog.Discovery) error {
	backend.Published = spec.(catalog.RawCapture)

	return nil
}

func (backend *Backend) PublishMaterialization(_ context.Context, _ string, _ string, spec catalog.MaterializationSpec) error {
	backend.Published = spec.(catalog.RawMaterialization)

	return nil
}

func (backend *Backend) DeleteCatalogEntry(_ context.Context, _ string) error {
	return nil
}

func (backend *Backend) DiscoverCapture(_ context.Context, _ string, _ string, _ catalog.CaptureSpec) (map[string]map[string]any, error) {
	return nil, nil
}

func (backend *Backend) ReadDataPlane(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (backend *Backend) ReadSpec(_ context.Context, _ string) (map[string]any, error) {
	return backend.Live, nil
}

// NewCapture returns the capture resource factory builds for connector, over the sealed live spec, a YAML document.
func NewCapture[C, R any](test *testing.T, factory func() resource.Resource, connector builder.Connector, live string) Entry[builder.CaptureSpec[C, R]] {
	test.Helper()

	codec, err := builder.NewCaptureCodec[C, R](connector)

	if err != nil {
		test.Fatal(err)
	}

	return newEntry(test, factory(), codec.Value, live)
}

// NewMaterialization returns the materialization resource factory builds for connector, over the sealed live spec, a
// YAML document.
func NewMaterialization[C, R any](test *testing.T, factory func() resource.Resource, connector builder.Connector, live string) Entry[builder.MaterializationSpec[C, R]] {
	test.Helper()

	codec, err := builder.NewMaterializationCodec[C, R](connector)

	if err != nil {
		test.Fatal(err)
	}

	return newEntry(test, factory(), codec.Value, live)
}

func newEntry[S any](test *testing.T, entryResource resource.Resource, value func(name string, spec S) (tftypes.Value, error), live string) Entry[S] {
	test.Helper()

	var ctx context.Context = context.Background()
	var schemaResp resource.SchemaResponse
	var configureResp resource.ConfigureResponse
	var backend *Backend = &Backend{}

	if err := yaml.Unmarshal(spectest.Dedent([]byte(live)), &backend.Live); err != nil {
		test.Fatalf("decoding the live spec: %v", err)
	}

	entryResource.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	if schemaResp.Diagnostics.HasError() {
		test.Fatalf("schema: %v", schemaResp.Diagnostics)
	}

	entryResource.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: &catalog.Session{Backend: backend, Tenant: Tenant}}, &configureResp)

	if configureResp.Diagnostics.HasError() {
		test.Fatalf("configure: %v", configureResp.Diagnostics)
	}

	return Entry[S]{Backend: backend, resource: entryResource, schema: schemaResp.Schema, value: value}
}

// ConfigPath returns the path of the config attribute under the nested attribute names.
func ConfigPath(names ...string) *tftypes.AttributePath {
	var path *tftypes.AttributePath = tftypes.NewAttributePath().WithAttributeName("config")

	for _, name := range names {
		path = path.WithAttributeName(name)
	}

	return path
}

// ValueDifferences lists the attributes whose value differs between got and want, one per line.
func ValueDifferences(got tftypes.Value, want tftypes.Value) string {
	differences, err := got.Diff(want)

	if err != nil {
		return err.Error()
	}

	var lines string

	for _, difference := range differences {
		lines += difference.String() + "\n"
	}

	return lines
}

// attributeValue returns the value at path, an error when value or a parent is null.
func attributeValue(value tftypes.Value, path *tftypes.AttributePath) (tftypes.Value, error) {
	if value.Type() == nil || value.IsNull() {
		return tftypes.Value{}, fmt.Errorf("no value at %s", path)
	}

	found, _, err := tftypes.WalkAttributePath(value, path)

	if err != nil {
		return tftypes.Value{}, err
	}

	attribute, isValue := found.(tftypes.Value)

	if !isValue {
		return tftypes.Value{}, fmt.Errorf("no value at %s", path)
	}

	return attribute, nil
}

// nullAttributes nulls the attributes whose path matching reports.
func nullAttributes(value tftypes.Value, matching func(path *tftypes.AttributePath) bool) (tftypes.Value, error) {
	return tftypes.Transform(value, func(path *tftypes.AttributePath, current tftypes.Value) (tftypes.Value, error) {
		if current.IsNull() || !matching(path) {
			return current, nil
		}

		return tftypes.NewValue(current.Type(), nil), nil
	})
}

// hashPath returns the path of the salted hash beside the secret at path.
func hashPath(path *tftypes.AttributePath) *tftypes.AttributePath {
	var steps []tftypes.AttributePathStep = path.Steps()
	var name tftypes.AttributeName = steps[len(steps)-1].(tftypes.AttributeName)

	return tftypes.NewAttributePathWithSteps(slices.Clone(steps[:len(steps)-1])).WithAttributeName(string(name) + translator.HashSuffix)
}

// bindingName reports whether path is the name of a binding, which the provider computes.
func bindingName(path *tftypes.AttributePath) bool {
	var steps []tftypes.AttributePathStep = path.Steps()

	return len(steps) == 3 && steps[0] == tftypes.AttributeName("bindings") && steps[2] == tftypes.AttributeName("name")
}

func (entry Entry[S]) state(raw tftypes.Value) tfsdk.State {
	return tfsdk.State{Schema: entry.schema, Raw: raw}
}

// WriteOnly reports whether the attribute at path is write-only, so that Terraform never stores it.
func (entry Entry[S]) WriteOnly(path *tftypes.AttributePath) bool {
	attribute, err := entry.schema.AttributeAtTerraformPath(context.Background(), path)

	return err == nil && attribute.IsWriteOnly()
}

func (entry Entry[S]) computed(path *tftypes.AttributePath) bool {
	attribute, err := entry.schema.AttributeAtTerraformPath(context.Background(), path)

	return err == nil && attribute.IsComputed()
}

// Config returns the configuration of the spec named name, as its HCL sets it.
func (entry Entry[S]) Config(test *testing.T, name string, configured S) tftypes.Value {
	test.Helper()

	config, err := entry.value(name, configured)

	if err == nil {
		config, err = nullAttributes(config, bindingName)
	}

	if err != nil {
		test.Fatal(err)
	}

	return config
}

// ImportState returns the state terraform import leaves for id: the imported one, refreshed. WarnsUnmanaged is whether
// the import must warn about live fields the provider doesn't manage.
func (entry Entry[S]) ImportState(test *testing.T, id string, warnsUnmanaged bool) tftypes.Value {
	test.Helper()

	state, diagnostics := entry.importState(test, id)

	if warned := diagnostics.WarningsCount() > 0; warned != warnsUnmanaged {
		test.Errorf("import warnings = %v, want a warning about unmanaged fields = %v", diagnostics.Warnings(), warnsUnmanaged)
	}

	return state
}

// importState returns the state terraform import leaves for id, refreshed, and the import warnings.
func (entry Entry[S]) importState(test *testing.T, id string) (tftypes.Value, diag.Diagnostics) {
	test.Helper()

	var importResp resource.ImportStateResponse = resource.ImportStateResponse{
		State: entry.state(tftypes.NewValue(entry.schema.Type().TerraformType(context.Background()), nil)),
	}

	entry.resource.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &importResp)

	if importResp.Diagnostics.HasError() {
		test.Fatalf("import: %v", importResp.Diagnostics)
	}

	return entry.Refresh(test, importResp.State.Raw), importResp.Diagnostics
}

// Refresh returns state as terraform refresh leaves it, which must report nothing.
func (entry Entry[S]) Refresh(test *testing.T, state tftypes.Value) tftypes.Value {
	test.Helper()

	var readResp resource.ReadResponse = resource.ReadResponse{State: entry.state(state)}

	entry.resource.Read(context.Background(), resource.ReadRequest{State: entry.state(state)}, &readResp)

	if readResp.Diagnostics.HasError() || readResp.Diagnostics.WarningsCount() > 0 {
		test.Fatalf("refresh: %v, want no diagnostics", readResp.Diagnostics)
	}

	return readResp.State.Raw
}

// proposedPlan returns the plan Terraform proposes for config over state: config without its write-only secrets, and
// with the state value of each computed attribute it leaves null, unknown instead when the plan changes anything.
func (entry Entry[S]) proposedPlan(test *testing.T, config tftypes.Value, state tftypes.Value) tftypes.Value {
	test.Helper()

	var computedAndUnset func(path *tftypes.AttributePath) bool = func(path *tftypes.AttributePath) bool {
		if !entry.computed(path) {
			return false
		}

		configured, err := attributeValue(config, path)

		return err != nil || configured.IsNull()
	}

	withoutSecrets, err := nullAttributes(config, entry.WriteOnly)

	if err != nil {
		test.Fatal(err)
	}

	proposed, err := tftypes.Transform(withoutSecrets, func(path *tftypes.AttributePath, current tftypes.Value) (tftypes.Value, error) {
		if !computedAndUnset(path) {
			return current, nil
		}

		if stored, err := attributeValue(state, path); err == nil {
			return stored, nil
		}

		return tftypes.NewValue(current.Type(), nil), nil
	})

	if err != nil {
		test.Fatal(err)
	}

	if proposed.Equal(state) {
		return proposed
	}

	proposed, err = tftypes.Transform(proposed, func(path *tftypes.AttributePath, current tftypes.Value) (tftypes.Value, error) {
		if !computedAndUnset(path) {
			return current, nil
		}

		return tftypes.NewValue(current.Type(), tftypes.UnknownValue), nil
	})

	if err != nil {
		test.Fatal(err)
	}

	return proposed
}

// Plan plans the configured spec named name over state, as terraform plan does, returning the configuration and the
// plan.
func (entry Entry[S]) Plan(test *testing.T, name string, configured S, state tftypes.Value) (tftypes.Value, resource.ModifyPlanResponse) {
	test.Helper()

	var config tftypes.Value = entry.Config(test, name, configured)
	var modifyPlanResp resource.ModifyPlanResponse = entry.modifyPlan(test, config, state)

	if modifyPlanResp.Diagnostics.HasError() {
		test.Fatalf("plan: %v", modifyPlanResp.Diagnostics)
	}

	if len(modifyPlanResp.RequiresReplace) > 0 {
		test.Errorf("plan replaces %v, want the imported entry kept", modifyPlanResp.RequiresReplace)
	}

	return config, modifyPlanResp
}

// modifyPlan plans config over state, as terraform plan does, errors included.
func (entry Entry[S]) modifyPlan(test *testing.T, config tftypes.Value, state tftypes.Value) resource.ModifyPlanResponse {
	test.Helper()

	var modifyPlanReq resource.ModifyPlanRequest = resource.ModifyPlanRequest{
		State:  entry.state(state),
		Plan:   tfsdk.Plan{Schema: entry.schema, Raw: entry.proposedPlan(test, config, state)},
		Config: tfsdk.Config{Schema: entry.schema, Raw: config},
	}
	var modifyPlanResp resource.ModifyPlanResponse = resource.ModifyPlanResponse{Plan: modifyPlanReq.Plan}

	entry.resource.(resource.ResourceWithModifyPlan).ModifyPlan(context.Background(), modifyPlanReq, &modifyPlanResp)

	return modifyPlanResp
}

// AssertPlansNoChanges checks that the configured spec plans exactly the imported state, without a warning, so
// terraform plan reports no changes.
func (entry Entry[S]) AssertPlansNoChanges(test *testing.T, name string, configured S, state tftypes.Value) {
	test.Helper()

	_, modifyPlanResp := entry.Plan(test, name, configured, state)

	if warnings := modifyPlanResp.Diagnostics.Warnings(); len(warnings) > 0 {
		test.Errorf("plan warnings = %v, want none", warnings)
	}

	if !modifyPlanResp.Plan.Raw.Equal(state) {
		test.Errorf("plan differs from the imported state, want no changes:\n%s", ValueDifferences(modifyPlanResp.Plan.Raw, state))
	}
}

// AssertPlansOnlySecretHashes checks that the configured spec, which sets the secrets at paths, plans the imported
// state plus the hash of each secret, so terraform plan shows those hashes as its only changes. Secrets aren't
// imported, so the first apply publishes the configured ones.
func (entry Entry[S]) AssertPlansOnlySecretHashes(test *testing.T, name string, configured S, state tftypes.Value, paths ...*tftypes.AttributePath) {
	test.Helper()

	_, modifyPlanResp := entry.Plan(test, name, configured, state)

	differences, err := modifyPlanResp.Plan.Raw.Diff(state)

	if err != nil {
		test.Fatal(err)
	}

	var changed []string
	var want []string

	for _, difference := range differences {
		changed = append(changed, difference.Path.String())

		if difference.Value1 == nil || difference.Value1.IsKnown() {
			test.Errorf("planned %s = %v, want it known after apply", difference.Path, difference.Value1)
		}
	}

	for _, path := range paths {
		want = append(want, hashPath(path).String())
	}

	slices.Sort(changed)
	slices.Sort(want)

	if !slices.Equal(changed, want) {
		test.Errorf("plan changes %v, want only the hashes of the configured secrets, %v", changed, want)
	}
}

// Apply applies the configured spec named name over state, as terraform apply does, returning the spec it published,
// nil when it left the live one as it is, and the plan warnings.
func (entry Entry[S]) Apply(test *testing.T, name string, configured S, state tftypes.Value) (map[string]any, diag.Diagnostics) {
	test.Helper()

	config, modifyPlanResp := entry.Plan(test, name, configured, state)

	var updateResp resource.UpdateResponse = resource.UpdateResponse{State: tfsdk.State{Schema: entry.schema}}

	entry.Backend.Published = nil

	entry.resource.Update(context.Background(), resource.UpdateRequest{
		State:  entry.state(state),
		Plan:   modifyPlanResp.Plan,
		Config: tfsdk.Config{Schema: entry.schema, Raw: config},
	}, &updateResp)

	if updateResp.Diagnostics.HasError() {
		test.Fatalf("apply: %v", updateResp.Diagnostics)
	}

	return entry.Backend.Published, modifyPlanResp.Diagnostics.Warnings()
}

// AssertAppliesWithoutPublishing checks that applying the configured spec over the imported state leaves the live spec
// as it is, publishing nothing. Unlike AssertPlansNoChanges, the spec may declare bindings, which the apply takes over
// from the live ones.
func (entry Entry[S]) AssertAppliesWithoutPublishing(test *testing.T, name string, configured S, state tftypes.Value) {
	test.Helper()

	if published, _ := entry.Apply(test, name, configured, state); published != nil {
		content, _ := yaml.Marshal(published)

		test.Errorf("the apply published a spec, want the live one left as it is:\n%s", content)
	}
}

// AssertWriteOnly checks that the secrets at paths, each of which the configured spec must set, are exactly its
// write-only attributes, each with a computed salted hash beside it. Terraform keeps write-only values out of plans
// and state.
func (entry Entry[S]) AssertWriteOnly(test *testing.T, name string, configured S, paths ...*tftypes.AttributePath) {
	test.Helper()

	var ctx context.Context = context.Background()
	var config tftypes.Value = entry.Config(test, name, configured)
	var set []string
	var want []string

	err := tftypes.Walk(config, func(path *tftypes.AttributePath, current tftypes.Value) (bool, error) {
		if !current.IsNull() && entry.WriteOnly(path) {
			set = append(set, path.String())
		}

		return true, nil
	})

	if err != nil {
		test.Fatal(err)
	}

	for _, path := range paths {
		var secret string

		want = append(want, path.String())

		if !entry.WriteOnly(path) {
			test.Errorf("%s isn't write-only", path)
			continue
		}

		if configured, err := attributeValue(config, path); err != nil || configured.As(&secret) != nil || secret == "" {
			test.Errorf("%s isn't set in the configuration, so the test can't tell it from an attribute left out", path)
		}

		if hash, err := entry.schema.AttributeAtTerraformPath(ctx, hashPath(path)); err != nil || !hash.IsComputed() || hash.IsOptional() || hash.IsWriteOnly() {
			test.Errorf("%s has no computed hash beside it (%v)", path, err)
		}
	}

	slices.Sort(set)
	slices.Sort(want)

	if !slices.Equal(set, want) {
		test.Errorf("the configuration sets the write-only attributes %v, want exactly the secrets listed, %v", set, want)
	}
}

// AssertCaptureSamplesRoundTrip checks each capture sample in directory converts to a Terraform value and back
// unchanged.
func AssertCaptureSamplesRoundTrip[C, R any](test *testing.T, connector builder.Connector, directory string) {
	test.Helper()

	codec, err := builder.NewCaptureCodec[C, R](connector)

	if err != nil {
		test.Fatal(err)
	}

	for _, file := range sampleFiles(test, directory) {
		for name, spec := range spectest.DecodeCaptures[builder.CaptureSpec[C, R]](test, file) {
			// The Terraform shape holds backfill triggers, not the counters Estuary keeps.
			for index := range spec.Bindings {
				spec.Bindings[index].Backfill = 0
			}

			value, err := codec.Value(name, spec)

			if err != nil {
				test.Fatalf("%s %s: converting to a Terraform value: %v", file, name, err)
			}

			gotName, got, err := codec.Spec(value)

			if err != nil {
				test.Fatalf("%s %s: converting back to a spec: %v", file, name, err)
			}

			if gotName != name || !reflect.DeepEqual(got, spec) {
				test.Errorf("%s %s: round trip = %s %+v, want %+v", file, name, gotName, got, spec)
			}
		}
	}
}

// AssertMaterializationSamplesRoundTrip checks each materialization sample in directory converts to a Terraform value
// and back unchanged.
func AssertMaterializationSamplesRoundTrip[C, R any](test *testing.T, connector builder.Connector, directory string) {
	test.Helper()

	codec, err := builder.NewMaterializationCodec[C, R](connector)

	if err != nil {
		test.Fatal(err)
	}

	for _, file := range sampleFiles(test, directory) {
		for name, spec := range spectest.DecodeMaterializations[builder.MaterializationSpec[C, R]](test, file) {
			value, err := codec.Value(name, spec)

			if err != nil {
				test.Fatalf("%s %s: converting to a Terraform value: %v", file, name, err)
			}

			gotName, got, err := codec.Spec(value)

			if err != nil {
				test.Fatalf("%s %s: converting back to a spec: %v", file, name, err)
			}

			if gotName != name || !reflect.DeepEqual(got, spec) {
				test.Errorf("%s %s: round trip = %s %+v, want %+v", file, name, gotName, got, spec)
			}
		}
	}
}

// caseVariant returns the name of the full.yaml sample in directory, its spec with only its first binding, that binding
// with its table, the R field tagged x-collection-name, in another case, and the table.
func caseVariant[C, R any](test *testing.T, directory string) (string, builder.MaterializationSpec[C, R], materialization.Binding[R], string) {
	test.Helper()

	var specs map[string]builder.MaterializationSpec[C, R] = spectest.DecodeMaterializations[builder.MaterializationSpec[C, R]](test, filepath.Join(directory, "full.yaml"))
	var names []string = slices.Sorted(maps.Keys(specs))
	var resourceType reflect.Type = reflect.TypeFor[R]()
	var field int = -1

	for index := range resourceType.NumField() {
		if catalog.CollectionNameField(resourceType.Field(index)) {
			field = index
		}
	}

	if field == -1 || len(names) == 0 || len(specs[names[0]].Bindings) == 0 {
		test.Fatalf("%s: want a full.yaml sample with a binding whose resource has an x-collection-name table", directory)
	}

	var spec builder.MaterializationSpec[C, R] = specs[names[0]]
	var variant materialization.Binding[R] = spec.Bindings[0]
	var tableValue reflect.Value = reflect.ValueOf(&variant.Resource).Elem().Field(field)
	var table string = tableValue.String()

	if upper := strings.ToUpper(table); upper != table {
		tableValue.SetString(upper)
	} else {
		tableValue.SetString(strings.ToLower(table))
	}

	spec.Bindings = spec.Bindings[:1]

	return names[0], spec, variant, table
}

// AssertTablesMatchIgnoringCase checks that the connector matches table names ignoring case: the first binding of the
// full.yaml sample in directory, declared again with its table in another case, plans as a duplicate resource.
func AssertTablesMatchIgnoringCase[C, R any](test *testing.T, factory func() resource.Resource, connector builder.Connector, directory string) {
	test.Helper()

	name, spec, variant, table := caseVariant[C, R](test, directory)

	spec.Bindings = append(spec.Bindings, variant)

	entry := NewMaterialization[C, R](test, factory, connector, "")

	var config tftypes.Value = entry.Config(test, name, spec)
	var state tftypes.Value = tftypes.NewValue(entry.schema.Type().TerraformType(context.Background()), nil)

	for _, diagnostic := range entry.modifyPlan(test, config, state).Diagnostics.Errors() {
		if strings.HasPrefix(diagnostic.Summary(), "Bindings bound to the same resource") {
			return
		}
	}

	test.Errorf("%s: table %q and its case variant planned as two bindings, want them matched ignoring case", directory, table)
}

// AssertTablesPairIgnoringCase checks that the connector pairs bindings by table ignoring case: with the first binding
// of the full.yaml sample in directory live and unmanaged after an import, declaring it with its table in another case
// updates that live binding in place, without planning a move to a new table.
func AssertTablesPairIgnoringCase[C, R any](test *testing.T, factory func() resource.Resource, connector builder.Connector, directory string) {
	test.Helper()

	name, spec, variant, table := caseVariant[C, R](test, directory)

	codec, err := builder.NewMaterializationCodec[C, R](connector)

	if err != nil {
		test.Fatal(err)
	}

	value, err := codec.Value(name, spec)

	var live map[string]any

	if err == nil {
		live, err = codec.Document(value)
	}

	if err != nil {
		test.Fatal(err)
	}

	for _, binding := range catalog.Bindings(live) {
		catalog.BindingResource(binding)[catalog.ResourceMetaKey] = map[string]any{"path": []any{table}}
	}

	entry := NewMaterialization[C, R](test, factory, connector, "")

	entry.Backend.Live = live

	state, _ := entry.importState(test, name)

	spec.Bindings = []materialization.Binding[R]{variant}

	published, warnings := entry.Apply(test, name, spec, state)

	if bindings := catalog.Bindings(published); len(bindings) != 1 || !reflect.DeepEqual(catalog.BindingResourcePath(bindings[0]), []string{table}) {
		test.Errorf("%s: published bindings = %v, want the live %q binding updated in place", directory, bindings, table)
	}

	for _, warning := range warnings {
		if strings.HasPrefix(warning.Summary(), "Bindings materialize into new tables") {
			test.Errorf("%s: plan warns %q, want a change of case kept in the same table", directory, warning.Summary())
		}
	}
}

func sampleFiles(test *testing.T, directory string) []string {
	test.Helper()

	files, err := filepath.Glob(filepath.Join(directory, "*.yaml"))

	if err != nil || len(files) == 0 {
		test.Fatalf("no samples in %s: %v", directory, err)
	}

	return files
}
