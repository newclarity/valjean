# Valjean development tasks

# Fetch newclarity modules straight from GitHub, never through Go's public
# proxy or checksum database, which keep every version they see.
export GOPRIVATE := "github.com/newclarity/*"

# Show available commands
help:
    @just --list

# Build bin/valjean
build:
    go build -o bin/valjean ./cmd/valjean

# Vet and run all tests
test:
    go vet ./...
    go test ./...

# Rewrite testdata/golden after an intended change to the output
update-golden:
    go test ./valjeanpkg -run TestConvertGolden -update

# Check the stability contracts with go-stability's gostab, built from the
# commit named here because it has no released version yet
lint:
    #!/usr/bin/env bash
    set -euo pipefail
    commit=ebafae94c7f44035bb06885472438bdf48939c13
    gostab="$(pwd)/.work/gostab-${commit:0:12}"
    if [ ! -x "${gostab}" ]; then
        src="$(mktemp -d)"
        trap 'rm -rf "${src}"' EXIT
        git clone -q https://github.com/mikeschinkel/go-stability "${src}"
        git -C "${src}" checkout -q "${commit}"
        mkdir -p .work
        go -C "${src}/cmd/gostab" build -o "${gostab}" .
    fi
    GOPROXY=off "${gostab}" lint

# Rewrite schemas/ after a change to a file format, and add missing contracts
contracts:
    go test ./valjeanpkg -run TestContracts -update-contracts

# Build the release archives and checksums.txt in dist/ from a tag's source
dist tag:
    #!/usr/bin/env bash
    set -euo pipefail
    root="$(pwd)"
    work="$(mktemp -d)"
    trap 'rm -rf "${work}"' EXIT
    rm -rf dist
    mkdir -p dist "${work}/src"
    git archive "refs/tags/{{tag}}" | tar -x -C "${work}/src"
    cd "${work}/src"
    # The licenses of the packages compiled in ask for their notices to ship
    # with the binary.
    notices="${work}/THIRD-PARTY-LICENSES.txt"
    # Homebrew puts Go's own LICENSE one folder above GOROOT.
    golicense="$(go env GOROOT)/LICENSE"
    if [ ! -f "${golicense}" ]; then golicense="$(go env GOROOT)/../LICENSE"; fi
    { echo "Go standard library"; echo; cat "${golicense}"; } > "${notices}"
    for target in darwin linux windows; do
        GOOS="${target}" go list -deps -f '{{{{with .Module}}{{{{if not .Main}}{{{{.Path}} {{{{.Version}} {{{{.Dir}}{{{{end}}{{{{end}}' ./cmd/valjean
    done | sort -u | while read -r path version dir; do
        found="$(find "${dir}" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) | sort)"
        if [ -z "${found}" ]; then echo "no license file: ${path}" >&2; exit 1; fi
        printf '\n----------------------------------------\n%s %s\n\n' "${path}" "${version}"
        echo "${found}" | while read -r file; do cat "${file}"; done
    done >> "${notices}"
    for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64 windows/amd64; do
        os="${target%/*}"
        arch="${target#*/}"
        out="${work}/${os}_${arch}"
        exe=valjean
        if [ "${os}" = windows ]; then exe=valjean.exe; fi
        mkdir -p "${out}"
        # -trimpath keeps this computer's paths out of the binary.
        CGO_ENABLED=0 GOOS="${os}" GOARCH="${arch}" go build -trimpath \
            -ldflags "-s -w -X github.com/newclarity/valjean/valjeanpkg/valjean.Version={{tag}}" \
            -o "${out}/${exe}" ./cmd/valjean
        cp LICENSE "${notices}" "${out}/"
        if [ "${os}" = windows ]; then
            (cd "${out}" && zip -q -X "${root}/dist/valjean_${os}_${arch}.zip" "${exe}" LICENSE THIRD-PARTY-LICENSES.txt)
        else
            COPYFILE_DISABLE=1 tar -C "${out}" --uid 0 --gid 0 --uname root --gname root \
                -czf "${root}/dist/valjean_${os}_${arch}.tar.gz" "${exe}" LICENSE THIRD-PARTY-LICENSES.txt
        fi
    done
    cd "${root}/dist"
    shasum -a 256 valjean_* > checksums.txt
    ls -lh
