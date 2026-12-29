package flowctl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	commoncatalog "github.com/estuary/terraform-provider-estuary/internal/commons/catalog"
	commonerrors "github.com/estuary/terraform-provider-estuary/internal/commons/errors"
	"github.com/estuary/terraform-provider-estuary/internal/utils"
	"gopkg.in/yaml.v3"
)

const dekafConfigFile string = "dekaf.config.yaml"

// withDeclaredBindings merges declared into the discovered capture name of the tree, see commoncatalog.MergeBindings.
func withDeclaredBindings(tree *catalogTree, name string, declared []any, identifier catalog.BindingsIdentifier, allBindings bool) error {
	var capture map[string]any = tree.capture(name)

	if capture == nil {
		return fmt.Errorf("discovered spec has no capture %s", name)
	}

	return commoncatalog.MergeBindings(capture, tree, declared, identifier, allBindings)
}

// resetsDirectory is the workspace directory the collections to reset are pulled into, imported from the spec file.
const resetsDirectory string = "resets"

// markResets sets reset and drops the publication ID of each pulled collection, so the control plane runs a dataflow
// reset, as the dashboard does.
func markResets(tree *catalogTree, collections []string) error {
	for _, name := range collections {
		collection, _, _ := tree.entry(collectionsKey, name)

		if collection == nil {
			return fmt.Errorf("collection %s to reset isn't in the pulled spec", name)
		}

		delete(collection, catalog.ExpectPubIDKey)

		collection[catalog.ResetKey] = true
	}

	return nil
}

// withImport adds file to the imports of the spec.
func withImport(spec []byte, file string) ([]byte, error) {
	var catalogSpec map[string]any

	if err := yaml.Unmarshal(spec, &catalogSpec); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", specFile, err)
	}

	imports, _ := catalogSpec[importKey].([]any)

	catalogSpec[importKey] = append(imports, file)

	return yaml.Marshal(catalogSpec)
}

func captureFiles(name string, spec catalog.CaptureSpec) (map[string][]byte, error) {
	content, err := yaml.Marshal(map[string]any{"captures": map[string]any{name: spec}})

	if err != nil {
		return nil, fmt.Errorf("marshaling capture %s: %w", name, err)
	}

	return map[string][]byte{specFile: content}, nil
}

func materializationFiles(name string, spec catalog.MaterializationSpec) (map[string][]byte, error) {
	var catalogSpec map[string]any = map[string]any{"materializations": map[string]any{name: spec}}

	document, err := utils.YAMLDocument(catalogSpec)

	if err != nil {
		return nil, fmt.Errorf("decoding materialization %s: %w", name, err)
	}

	var dekaf map[string]any = utils.Lookup(document, "materializations", name, catalog.EndpointKey, "dekaf")

	if dekaf == nil || dekaf[catalog.ConfigKey] == nil {
		content, err := yaml.Marshal(catalogSpec)

		if err != nil {
			return nil, fmt.Errorf("marshaling materialization %s: %w", name, err)
		}

		return map[string][]byte{specFile: content}, nil
	}

	config, err := yaml.Marshal(dekaf[catalog.ConfigKey])

	if err != nil {
		return nil, fmt.Errorf("marshaling Dekaf config of %s: %w", name, err)
	}

	dekaf[catalog.ConfigKey] = dekafConfigFile

	content, err := yaml.Marshal(document)

	if err != nil {
		return nil, fmt.Errorf("marshaling materialization %s: %w", name, err)
	}

	return map[string][]byte{specFile: content, dekafConfigFile: config}, nil
}

// publish publishes files after the optional prepare step completes them, dataPlane applying only to new entries.
// A refused publication ID fails as a conflict, see commonerrors.MarkPublicationConflict, whether the publication or
// the prepare step, such as the discovery of a new capture, is refused.
func (client *Client) publish(ctx context.Context, files map[string][]byte, dataPlane string, prepare func(ctx context.Context, directory string) error) error {
	ctx, cancel := client.connectorContext(ctx, "Publishing spec", files)

	defer cancel()

	return inWorkspace(files, func(directory string) error {
		if prepare != nil {
			if err := prepare(ctx, directory); err != nil {
				return commonerrors.MarkPublicationConflict(err)
			}
		}

		_, err := client.execCommand(ctx, withDataPlane([]string{"catalog", "publish", "--source", filepath.Join(directory, specFile), "--auto-approve"}, "--init-data-plane", dataPlane)...)

		return commonerrors.MarkPublicationConflict(err)
	})
}

// addDiscovered discovers the binding-less capture on dataPlane and lays the declared bindings over it, failing on
// missing collections discovery doesn't define. Without discovery.AllBindings, it keeps only declared bindings and
// missing collections.
func (client *Client) addDiscovered(ctx context.Context, directory string, name string, dataPlane string, declared []any, discovery catalog.Discovery, missing []string) error {
	tree, err := client.discover(ctx, directory, dataPlane)

	if err != nil {
		return err
	}

	if err := withDeclaredBindings(tree, name, declared, discovery.Identifier, discovery.AllBindings); err != nil {
		return err
	}

	if !discovery.AllBindings {
		commoncatalog.KeepCollections(tree, missing)
	}

	if err := commoncatalog.RequireCollections(tree, missing); err != nil {
		return err
	}

	return tree.write()
}

// addResetsStep returns the step adding the collections to reset, nil without any.
func (client *Client) addResetsStep(resets []string) func(ctx context.Context, directory string) error {
	if len(resets) == 0 {
		return nil
	}

	return func(ctx context.Context, directory string) error {
		return client.addResets(ctx, directory, resets)
	}
}

// addResets pulls the collections to reset into the resets directory of the workspace, marks them, see markResets,
// and imports them from the spec file, so they publish along with it.
func (client *Client) addResets(ctx context.Context, directory string, collections []string) error {
	if err := os.Mkdir(filepath.Join(directory, resetsDirectory), 0700); err != nil {
		return fmt.Errorf("creating the workspace of the collections to reset: %w", err)
	}

	tree, err := client.pull(ctx, filepath.Join(directory, resetsDirectory), collections...)

	if err != nil {
		return err
	}

	if err := markResets(tree, collections); err != nil {
		return err
	}

	if err := tree.write(); err != nil {
		return err
	}

	return rewriteSpec(directory, func(spec []byte) ([]byte, error) {
		return withImport(spec, resetsDirectory+"/"+specFile)
	})
}

// PublishCapture publishes the capture spec, dataflow resetting the resets collections. With discovery, it discovers
// the capture first, as the dashboard does, to define the collections Estuary doesn't have yet. DataPlane is the one
// the discovery runs on and the capture and collections Estuary doesn't have yet are created in.
func (client *Client) PublishCapture(ctx context.Context, name string, dataPlane string, spec catalog.CaptureSpec, resets []string, discovery *catalog.Discovery) error {
	var missing []string
	var err error

	if discovery != nil {
		missing, err = client.missingCollections(ctx, discovery.Collections)
	}

	if err != nil {
		return err
	}

	if discovery == nil || (!discovery.AllBindings && len(missing) == 0) {
		files, err := captureFiles(name, spec)

		if err != nil {
			return err
		}

		return client.publish(ctx, files, dataPlane, client.addResetsStep(resets))
	}

	document, err := utils.YAMLDocument(spec)

	if err != nil {
		return fmt.Errorf("decoding capture %s: %w", name, err)
	}

	var declared []any = catalog.Bindings(document)

	// Discovery runs without the declared bindings, whose collections may not exist yet.
	document[catalog.BindingsKey] = []any{}

	files, err := captureFiles(name, catalog.RawCapture(document))

	if err != nil {
		return err
	}

	var addResets func(ctx context.Context, directory string) error = client.addResetsStep(resets)

	return client.publish(ctx, files, dataPlane, func(ctx context.Context, directory string) error {
		if err := client.addDiscovered(ctx, directory, name, dataPlane, declared, *discovery, missing); err != nil || addResets == nil {
			return err
		}

		return addResets(ctx, directory)
	})
}

// missingCollections returns the collections of names Estuary doesn't have, in order.
func (client *Client) missingCollections(ctx context.Context, names []string) ([]string, error) {
	var missing []string

	if len(names) == 0 {
		return nil, nil
	}

	err := inWorkspace(nil, func(directory string) error {
		tree, err := client.pull(ctx, directory, names...)

		if err == nil {
			missing = commoncatalog.UndefinedCollections(names, tree.Defined)
		}

		return err
	})

	return missing, err
}

// PublishMaterialization publishes the materialization spec, a new one being created in dataPlane.
func (client *Client) PublishMaterialization(ctx context.Context, name string, dataPlane string, spec catalog.MaterializationSpec) error {
	files, err := materializationFiles(name, spec)

	if err != nil {
		return err
	}

	return client.publish(ctx, files, dataPlane, nil)
}
