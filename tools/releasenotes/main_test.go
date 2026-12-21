package main

import "testing"

func TestReleaseNotes(t *testing.T) {
	const changelog = "# Changelog\n\n## Unreleased\n\nPending changes\n\n" +
		"## 0.1.30 (December 4, 2026)\n\nOther changes\n\n" +
		"## 0.1.3 (November 10, 2026)\n\nFEATURES:\n\n" +
		"* **New Resource:** `estuary_source_mysql`\n" +
		"* **New Data Source:** `estuary_source_mysql`\n\n" +
		"NOTES:\n\n* Import `estuary_source_mysql` first.\n\n" +
		"## 0.1.2 (November 1, 2026)\n\nOlder changes"
	const want = "FEATURES:\n\n" +
		"* **New Resource:** [`estuary_source_mysql`](https://registry.terraform.io/providers/estuary/estuary/0.1.3/docs/resources/source_mysql)\n" +
		"* **New Data Source:** [`estuary_source_mysql`](https://registry.terraform.io/providers/estuary/estuary/0.1.3/docs/data-sources/source_mysql)\n\n" +
		"NOTES:\n\n* Import `estuary_source_mysql` first."
	got, err := releaseNotes(changelog, "v0.1.3")
	if err != nil || got != want {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
}

func TestInvalidReleaseNotes(t *testing.T) {
	for name, changelog := range map[string]string{
		"missing":   "## Unreleased\n\nUpcoming\n\n## 0.1.30\nOther release",
		"empty":     "## 0.1.3\n\n  \n## 0.1.2\nOther release",
		"duplicate": "## 0.1.3\nFirst\n## 0.1.3\nSecond",
	} {
		if _, err := releaseNotes(changelog, "v0.1.3"); err == nil {
			t.Errorf("accepted %s entry", name)
		}
	}
}
