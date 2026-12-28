#!/bin/sh
# Prints the licenses of the code in a release binary, which must travel with it: Go's, its modules', the
# vendored C's and those of musl and zig, which link it static. Run from the repository's root.
set -eu

echo "==== Go (https://go.dev)"
echo
cat "$(go env GOROOT)/LICENSE"

modules=$(CGO_ENABLED=1 GOOS=linux go list -deps \
	-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/armcade | sort -u)
echo "$modules" | while read -r path version dir; do
	printf '\n\n==== %s %s (https://pkg.go.dev/%s@%s)\n\n' "$path" "$version" "$path" "$version"
	cat "$dir"/LICENSE*
	if [ -f "$dir/NOTICE" ]; then
		cat "$dir/NOTICE"
	fi
done

find internal scripts/licenses -name 'LICENSE*' | sort | while read -r file; do
	printf '\n\n==== %s\n\n' "$file"
	cat "$file"
done
