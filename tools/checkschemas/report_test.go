package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDriftIssue(test *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		test.Skip("the GitHub Actions report script needs jq")
	}

	dir := test.TempDir()
	test.Setenv("RUNNER_TEMP", dir)
	test.Setenv("GITHUB_REPOSITORY", "acmeCo/provider")
	test.Setenv("GITHUB_SERVER_URL", "https://github.com")
	test.Setenv("GITHUB_RUN_ID", "123")
	test.Setenv("GITHUB_RUN_ATTEMPT", "1")
	test.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	test.Setenv("GH_TOKEN", "")
	test.Setenv("GITHUB_TOKEN", "")

	const fakeGH = `#!/bin/bash
set -eu
[[ "$1" == api ]]
if [[ "$2" == --paginate ]]; then
  [[ "$3" == "repos/acmeCo/provider/issues?state=open&"* ]]
  cat "$RUNNER_TEMP/pages"
  exit 0
fi
echo "$2 $4" >> "$RUNNER_TEMP/writes"
for arg in "$@"; do
  if [[ "$arg" == body=@* ]]; then
    cat "${arg#body=@}"
    exit 0
  fi
done
exit 1
`
	write := func(name, data string) {
		test.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o700); err != nil {
			test.Fatal(err)
		}
	}
	write("gh", fakeGH)
	const other = `[{"number":1,"user":{"login":"maintainer"},"body":"<!-- estuary:connector-schema-drift -->"},{"number":2,"pull_request":{},"user":{"login":"github-actions[bot]"},"body":"<!-- estuary:connector-schema-drift -->"}]`
	write("pages", other)
	write("diff", "+ endpoint/properties/first\n")
	run := func() (string, error) {
		output, err := exec.CommandContext(test.Context(), "bash", "report.sh", filepath.Join(dir, "diff")).CombinedOutput()
		return string(output), err
	}
	body, err := run()
	if err != nil || !strings.Contains(body, "/actions/runs/123/attempts/1") || !strings.Contains(body, "+ endpoint/properties/first") {
		test.Fatalf("creating issue: %v, %s", err, body)
	}

	saved, err := json.Marshal(body + "\n\nMaintainer notes")
	if err != nil {
		test.Fatal(err)
	}
	write("pages", other+"\n"+`[{"number":42,"user":{"login":"github-actions[bot]"},"body":`+string(saved)+`}]`)
	write("diff", "~ resource/properties/second\n")
	test.Setenv("GITHUB_RUN_ATTEMPT", "2")
	updated, err := run()
	if err != nil || !strings.Contains(updated, "/attempts/2") || !strings.Contains(updated, "~ resource/properties/second") ||
		strings.Contains(updated, "endpoint/properties/first") || !strings.HasSuffix(updated, "\n\nMaintainer notes") {
		test.Fatalf("updating issue: %v, %s", err, updated)
	}

	write("pages", "invalid JSON")
	if _, err := run(); err == nil {
		test.Fatal("expected failure on invalid issue list")
	}
	writes, err := os.ReadFile(filepath.Join(dir, "writes"))
	if err != nil || string(writes) != "repos/acmeCo/provider/issues POST\nrepos/acmeCo/provider/issues/42 PATCH\n" {
		test.Fatalf("writes = %q, err = %v", writes, err)
	}
}
