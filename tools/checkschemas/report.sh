#!/usr/bin/env bash
# Publish only the checker's drift report. Keep discussion and maintainer notes intact.
set -euo pipefail

report=${1:?expected a drift report}
test -s "$report"
issues="repos/$GITHUB_REPOSITORY/issues"
run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT"
marker='<!-- estuary:connector-schema-drift -->'
end='<!-- end:connector-schema-drift -->'

# List issues directly so an immediate rerun doesn't depend on GitHub search indexing.
existing=$(gh api --paginate "$issues?state=open&creator=github-actions%5Bbot%5D&per_page=100" |
  jq -sc --arg marker "$marker" '
    [ .[][] | select(.pull_request == null and .user.login == "github-actions[bot]"
                     and ((.body // "") | startswith($marker))) ]
    | if length > 1 then error("Multiple open connector drift issues") else .[0] end')

body="$RUNNER_TEMP/connector-drift.md"
{
  echo "$marker"
  echo "The [latest check]($run) found differences between public connector images and the provider snapshots."
  echo
  echo '## Changed schema paths'
  echo
  echo 'The full report is in the run log. `+` means added, `-` removed and `~` changed.'
  echo
  sed 's/^/    /' "$report"
  if [[ $(wc -c < "$report") -ge 48000 ]]; then
    printf '\n    … see the workflow log for the full diff.\n'
  fi
  echo
  echo '## Review the changes'
  echo
  echo '1. With Docker running, run `go run ./tools/checkschemas -update` and inspect the snapshot changes.'
  echo '2. Update the Go mappings, samples and connector documentation. Split any shared snapshots whose images diverged.'
  echo '3. Run `go test ./internal/catalog/... ./tools/checkschemas`, `go generate ./...` and `go run ./tools/checkschemas`.'
  echo
  echo 'The workflow refreshes this section on drift. Put notes below the marker or in comments.'
  printf '%s' "$end"
} > "$body"

if [[ "$existing" == null ]]; then
  gh api "$issues" --method POST -f title='Connector schema drift' -F "body=@$body" --jq .html_url
else
  number=$(jq -r '.number' <<< "$existing")
  jq -jr --arg end "$end" '.body | if contains($end) then .[index($end) + ($end | length):] else error("Missing end marker") end' <<< "$existing" >> "$body"
  gh api "$issues/$number" --method PATCH -F "body=@$body" --jq .html_url
fi
