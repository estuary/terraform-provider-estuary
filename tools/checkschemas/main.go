// Command checkschemas compares connector snapshots with the schemas returned by the registered connector images.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/capture/mongodb"
	"github.com/estuary/terraform-provider-estuary/internal/catalog/spectest"
	"github.com/estuary/terraform-provider-estuary/internal/provider"
	"github.com/estuary/terraform-provider-estuary/internal/resources/builder"
)

// errDrift distinguishes a completed comparison from an operational failure.
var errDrift = errors.New("connector schema drift")

func main() {
	update := flag.Bool("update", false, "write changed snapshots after checking all image tags")
	flag.Parse()

	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(context.Background(), *update); err != nil {
		if errors.Is(err, errDrift) {
			// The workflow only publishes stdout for this exit status.
			fmt.Println(err)
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type target struct {
	image    string
	protocol string
	file     string
}

func targets(ctx context.Context) ([]target, error) {
	var result []target
	var registry provider.EstuaryProvider

	for _, factory := range registry.Resources(ctx) {
		registered := factory()
		entry, ok := registered.(interface {
			ConnectorConfig() (builder.Connector, reflect.Type)
		})
		if !ok {
			return nil, fmt.Errorf("%T has no connector metadata", registered)
		}

		connector, config := entry.ConnectorConfig()
		if config == nil {
			return nil, fmt.Errorf("%s has no config type", connector.TypeName)
		}

		pkg, ok := strings.CutPrefix(config.PkgPath(), "github.com/estuary/terraform-provider-estuary/internal/catalog/")
		if !ok {
			return nil, fmt.Errorf("%s: unexpected config package %s", connector.TypeName, config.PkgPath())
		}
		if pkg == "materialization/dekaf" && connector.Image == "" {
			continue
		}

		protocol, _, _ := strings.Cut(pkg, "/")
		dir := filepath.Join("internal/catalog", pkg)
		// DocumentDB shares the MongoDB types but publishes its own schema.
		if connector.Image == mongodb.ImageAmazonDocumentDB {
			dir = filepath.Join(dir, "testdata/documentdb")
		}

		if tag := strings.LastIndex(connector.Image, ":"); tag <= strings.LastIndex(connector.Image, "/") || tag == len(connector.Image)-1 {
			return nil, fmt.Errorf("%s: expected a tagged connector image", connector.TypeName)
		}

		result = append(result, target{connector.Image, protocol, filepath.Join(dir, spectest.SchemaFile)})
	}

	if len(result) == 0 {
		return nil, errors.New("no registered connector images")
	}

	return result, nil
}

func run(ctx context.Context, update bool) error {
	entries, err := targets(ctx)
	if err != nil {
		return err
	}

	dir, err := os.MkdirTemp("", "checkschemas-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	schemas, err := collect(entries, func(entry target) (catalog.ConnectorSchema, error) {
		fmt.Fprintln(os.Stderr, "Checking", entry.image)
		return imageSchema(ctx, dir, entry)
	})
	if err != nil {
		return err
	}

	return compare(os.Stdout, schemas, update)
}

func imageSchema(ctx context.Context, dir string, entry target) (catalog.ConnectorSchema, error) {
	var schema catalog.ConnectorSchema
	// A single task selects the connector protocol. Spec needs neither bindings nor credentials.
	source := fmt.Sprintf(`%ss:
  acmeCo/check:
    endpoint:
      connector:
        image: %q
        config: {}
    bindings: []
`, entry.protocol, entry.image)

	file, err := os.CreateTemp(dir, "*.flow.yaml")
	if err != nil {
		return schema, err
	}
	_, err = file.WriteString(source)
	closeErr := file.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return schema, err
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "flowctl", "raw", "spec", "--source", file.Name())
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return schema, ctx.Err()
	}
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) && len(failed.Stderr) > 0 {
			return schema, fmt.Errorf("flowctl raw spec: %w: %s", err, bytes.TrimSpace(failed.Stderr))
		}
		return schema, fmt.Errorf("flowctl raw spec: %w", err)
	}

	return decode(output)
}

func decode(output []byte) (catalog.ConnectorSchema, error) {
	var response struct {
		ConfigSchema         map[string]any
		ResourceConfigSchema map[string]any
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return catalog.ConnectorSchema{}, fmt.Errorf("decoding flowctl raw spec: %w", err)
	}
	if len(response.ConfigSchema) == 0 || len(response.ResourceConfigSchema) == 0 {
		return catalog.ConnectorSchema{}, errors.New("missing configSchema or resourceConfigSchema")
	}

	return catalog.ConnectorSchema{Endpoint: response.ConfigSchema, Resource: response.ResourceConfigSchema}, nil
}

type snapshot struct {
	images []string
	schema catalog.ConnectorSchema
}

// collect checks every image and rejects incomplete or conflicting results before any snapshot is written.
func collect(entries []target, fetch func(target) (catalog.ConnectorSchema, error)) (map[string]snapshot, error) {
	results := make([]catalog.ConnectorSchema, len(entries))
	failures := make([]error, len(entries))
	// Limit simultaneous Docker pulls and report errors in registry order.
	limit := make(chan struct{}, 3)
	var group sync.WaitGroup
	for index, entry := range entries {
		limit <- struct{}{}
		group.Go(func() {
			defer func() { <-limit }()
			results[index], failures[index] = fetch(entry)
		})
	}
	group.Wait()

	for index, failure := range failures {
		if failure != nil {
			failures[index] = fmt.Errorf("%s: %w", entries[index].image, failure)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return nil, err
	}

	schemas := make(map[string]snapshot)
	var conflicts []string
	for index, entry := range entries {
		shared, exists := schemas[entry.file]
		if exists && !reflect.DeepEqual(shared.schema, results[index]) {
			paths := schemaDifferences(shared.schema, results[index])
			conflicts = append(conflicts, fmt.Sprintf("%s differs from %s, split their shared snapshot %s\n  %s",
				entry.image, shared.images[0], entry.file, strings.Join(paths, "\n  ")))
			continue
		}
		schemas[entry.file] = snapshot{append(shared.images, entry.image), results[index]}
	}
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("%w\n%s", errDrift, strings.Join(conflicts, "\n"))
	}

	return schemas, nil
}

func compare(out io.Writer, schemas map[string]snapshot, update bool) error {
	var changed, images int
	for _, file := range slices.Sorted(maps.Keys(schemas)) {
		live := schemas[file]
		images += len(live.images)
		content, err := os.ReadFile(file)
		var paths []string
		if errors.Is(err, os.ErrNotExist) {
			paths = []string{"missing snapshot"}
		} else if err != nil {
			return err
		} else {
			var saved catalog.ConnectorSchema
			if err := json.Unmarshal(content, &saved); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			paths = schemaDifferences(saved, live.schema)
		}

		if len(paths) == 0 {
			continue
		}
		changed++
		if _, err := fmt.Fprintf(out, "%s (%s)\n  %s\n", file, strings.Join(live.images, ", "), strings.Join(paths, "\n  ")); err != nil {
			return err
		}
		if update {
			var buffer bytes.Buffer
			encoder := json.NewEncoder(&buffer)
			encoder.SetEscapeHTML(false)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(live.schema); err != nil {
				return err
			}
			if err := os.WriteFile(file, buffer.Bytes(), 0o644); err != nil {
				return err
			}
		}
	}

	if changed > 0 && !update {
		return fmt.Errorf("%w detected. Run go run ./tools/checkschemas -update and review the diff", errDrift)
	}
	_, err := fmt.Fprintf(out, "Checked %d images against %d snapshots, updated %d.\n", images, len(schemas), changed)

	return err
}

func schemaDifferences(saved, live catalog.ConnectorSchema) []string {
	paths := differences("endpoint", saved.Endpoint, live.Endpoint)
	paths = append(paths, differences("resource", saved.Resource, live.Resource)...)
	slices.Sort(paths)

	return paths
}

// differences reports changed paths without printing schema values.
func differences(path string, saved, live any) []string {
	var paths []string
	switch before := saved.(type) {
	case map[string]any:
		if after, ok := live.(map[string]any); ok {
			for key, value := range before {
				if next, found := after[key]; found {
					paths = append(paths, differences(path+"/"+key, value, next)...)
				} else {
					paths = append(paths, "- "+path+"/"+key)
				}
			}
			for key := range after {
				if _, found := before[key]; !found {
					paths = append(paths, "+ "+path+"/"+key)
				}
			}
			return paths
		}
	case []any:
		if after, ok := live.([]any); ok && len(before) == len(after) {
			for index, value := range before {
				paths = append(paths, differences(fmt.Sprintf("%s/%d", path, index), value, after[index])...)
			}
			return paths
		}
	}
	if !reflect.DeepEqual(saved, live) {
		return []string{"~ " + path}
	}

	return nil
}
