# system-management-skills: build, check and release the MCP servers.
#
# Every category ships two binaries: <category>-ro (built without the dcwrite tag, no write
# tool) and <category> (built with -tags dcwrite). Rules: AGENTS.md.

set shell := ["bash", "-euo", "pipefail", "-c"]

categories := "zabbix"
targets := "linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/arm64"
version_var := "github.com/monobilisim/system-management-skills/core/mcpserver.Version"
staticcheck := "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
cyclonedx := "github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0"

default:
    @just --list

# Build both variants into bin/: one category, or every category when none is given.
build category="":
    for c in {{ if category == "" { categories } else { category } }}; do \
        go build -trimpath -o "bin/$c-ro" "./$c/cmd/$c-ro"; \
        go build -trimpath -tags dcwrite -o "bin/$c" "./$c/cmd/$c"; \
    done

# Test the shared core and one category (or all) in both variants.
test category="":
    for c in {{ if category == "" { categories } else { category } }}; do \
        go test ./core/... "./$c/..."; \
        go test -tags dcwrite ./core/... "./$c/..."; \
    done

# Test the write tools (full variant, fakes only) of one category, or all.
test-writes category="":
    for c in {{ if category == "" { categories } else { category } }}; do go test -tags dcwrite "./$c/..."; done

# Format Go code with gofmt (what go fmt runs): core and one category, or everything when none is given.
format category="":
    gofmt -l -w core {{ if category == "" { categories } else { category } }}

# Format check, vet and staticcheck in both variants, then lint-skills: one category, or all.
lint category="":
    #!/usr/bin/env bash
    set -euo pipefail
    cats="{{ if category == "" { categories } else { category } }}"
    bad="$(gofmt -l core $cats)"
    [[ -z "$bad" ]] || { echo "$bad"; echo "run just format"; exit 1; }
    for c in $cats; do
        go vet ./core/... "./$c/..."
        go vet -tags dcwrite ./core/... "./$c/..."
        go run {{staticcheck}} ./core/... "./$c/..."
        go run {{staticcheck}} -tags dcwrite ./core/... "./$c/..."
    done
    just lint-skills {{category}}

# Check skills: no write tool in skills/, every tool they name exists in <category>-ro.
lint-skills category="": (build category)
    for c in {{ if category == "" { categories } else { category } }}; do \
        go run ./core/cmd/lint-skills -full "bin/$c" -ro "bin/$c-ro" "./$c"; \
    done

# Prove that <category>-ro holds only read tools: one category, or all.
check-readonly category="": (build category)
    for c in {{ if category == "" { categories } else { category } }}; do \
        go run ./core/cmd/check-readonly "$c" "bin/$c-ro"; \
    done

# Run the read-only variant over stdio. Pass --config <file>.
run category *args:
    go run ./{{category}}/cmd/{{category}}-ro {{args}}

# Release: checks, binaries, skills zips, SBOM, signed checksums, local tag. Pushes nothing.
release category version:
    #!/usr/bin/env bash
    set -euo pipefail
    c={{category}}; v={{version}}
    [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "version must be X.Y.Z"; exit 1; }
    [[ -z "$(git status --porcelain)" ]] || { echo "the working tree is not clean"; exit 1; }
    if grep -q '^replace' "$c/go.mod"; then
        echo "$c/go.mod still replaces core with ../core: tag core first and require that version"; exit 1
    fi
    command -v cosign >/dev/null || { echo "cosign is needed to sign the release"; exit 1; }
    [[ -n "${COSIGN_KEY:-}" ]] || { echo "set COSIGN_KEY to the signing key reference"; exit 1; }
    just check-readonly "$c"
    just lint
    just test "$c"
    out="dist/$c/v$v"; rm -rf "$out"; mkdir -p "$out"
    for t in {{targets}}; do
        os="${t%/*}"; arch="${t#*/}"; ext=""; [[ "$os" == windows ]] && ext=".exe"
        GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X {{version_var}}=$v" \
            -o "$out/$c-ro_${v}_${os}_${arch}${ext}" "./$c/cmd/$c-ro"
        GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -tags dcwrite -ldflags "-s -w -X {{version_var}}=$v" \
            -o "$out/${c}_${v}_${os}_${arch}${ext}" "./$c/cmd/$c"
    done
    legal=(LICENSE)
    for f in "$c/LICENSE-APACHE" "$c/NOTICE"; do [[ -f "$f" ]] && legal+=("$f"); done
    zip -qr "$out/$c-ro-skills_$v.zip" "$c/skills" "${legal[@]}"
    if [[ -d "$c/skills-write" ]]; then
        zip -qr "$out/$c-skills_$v.zip" "$c/skills" "$c/skills-write" "${legal[@]}"
    else
        zip -qr "$out/$c-skills_$v.zip" "$c/skills" "${legal[@]}"
    fi
    (cd "$c" && go run {{cyclonedx}} app -json -main "cmd/$c-ro" -output "../$out/$c-ro_${v}.sbom.json")
    (cd "$c" && go run {{cyclonedx}} app -json -main "cmd/$c" -output "../$out/${c}_${v}.sbom.json")
    (cd "$out" && sha256sum -- * > SHA256SUMS)
    cosign sign-blob --yes --key "$COSIGN_KEY" --output-signature "$out/SHA256SUMS.sig" "$out/SHA256SUMS"
    git tag -a "$c/v$v" -m "$c v$v"
    echo "released $c v$v into $out; push the tag yourself: git push origin $c/v$v"

# Test the npm launcher and installers (node --test, fakes only).
test-npm:
    node --test npm/test/

# Write both npm packages of a release into dist/npm/ from dist/<category>/v<version>/. CI publishes.
pack-npm category version:
    node npm/pack.mjs category {{category}} {{version}}

# Write the installer packages into dist/npm/. CI publishes them on tag installer/v<version>.
pack-installer version:
    node npm/pack.mjs installer {{version}}

# Remove build output.
clean:
    rm -rf bin dist
