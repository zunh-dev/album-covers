#!/usr/bin/env bash
# Lists direct and indirect Go module dependencies with their current version
# and newest available version via `go list -m -u`.
# Run from anywhere inside the repository. Needs network access to proxy.golang.org.
set -euo pipefail

printf '%-38s %-14s %-14s %s\n' MODULE CURRENT LATEST STATUS
go list -m -u -f '{{if not .Main}}{{.Path}} {{.Version}} {{if .Update}}{{.Update.Version}}{{else}}-{{end}} {{if .Indirect}}indirect{{else}}direct{{end}}{{end}}' all |
  awk 'NF > 0' |
  while read -r mod current latest kind; do
    if [[ "$latest" == "-" ]]; then
      printf '%-38s %-14s %-14s %s\n' "$mod" "$current" "$current" "up to date ($kind)"
    else
      printf '%-38s %-14s %-14s %s\n' "$mod" "$current" "$latest" "update available ($kind)"
    fi
  done
