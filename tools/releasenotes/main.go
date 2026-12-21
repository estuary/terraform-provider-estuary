// Command releasenotes prints the GitHub release notes for a provider tag.
package main

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./tools/releasenotes vX.Y.Z")
	}
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		log.Fatal(err)
	}
	notes, err := releaseNotes(string(changelog), os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(notes)
}

func releaseNotes(changelog, tag string) (string, error) {
	version := strings.TrimPrefix(tag, "v")
	var notes string
	var found bool
	for _, section := range strings.Split("\n"+changelog, "\n## ")[1:] {
		heading, body, _ := strings.Cut(section, "\n")
		number, _, _ := strings.Cut(heading, " ")
		if number != version || number == "Unreleased" {
			continue
		}
		if found {
			return "", fmt.Errorf("duplicate CHANGELOG.md entries for %s", tag)
		}
		found = true
		notes = strings.TrimSpace(body)
	}
	if notes == "" {
		return "", fmt.Errorf("missing or empty CHANGELOG.md entry for %s", tag)
	}

	// Pin links so older releases keep pointing to the schema they shipped.
	base := "https://registry.terraform.io/providers/estuary/estuary/" + version + "/docs/"
	for kind, path := range map[string]string{"Resource": "resources", "Data Source": "data-sources"} {
		prefix := "* **New " + kind + ":** "
		pattern := regexp.MustCompile("(?m)^" + regexp.QuoteMeta(prefix) + "`estuary_([a-z0-9_]+)`")
		notes = pattern.ReplaceAllString(notes, prefix+"[`estuary_$1`]("+base+path+"/$1)")
	}
	return notes, nil
}
