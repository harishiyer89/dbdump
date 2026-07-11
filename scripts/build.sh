#!/usr/bin/env bash
#
# Cross-compiles the dbdump binary for every supported platform.
#
# Usage:
#   scripts/build.sh              # build all platforms into dist/
#   scripts/build.sh --local      # build only for the host OS/arch, into dist/
#   scripts/build.sh --archive    # also produce .tar.gz/.zip release archives
#   scripts/build.sh --clean      # remove dist/ before building
#
# Environment overrides:
#   VERSION   version string embedded in the binary (default: git describe, or "dev")
#   OUT_DIR   output directory (default: dist)

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

MODULE="github.com/littlebitlabs/dbdump"
BIN_NAME="dbdump"
OUT_DIR="${OUT_DIR:-dist}"

LOCAL_ONLY=false
MAKE_ARCHIVES=false
CLEAN=false
for arg in "$@"; do
	case "$arg" in
	--local) LOCAL_ONLY=true ;;
	--archive | --archives) MAKE_ARCHIVES=true ;;
	--clean) CLEAN=true ;;
	-h | --help)
		sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "unknown option: $arg" >&2
		exit 1
		;;
	esac
done

if [[ "$CLEAN" == true ]]; then
	rm -rf "$OUT_DIR"
fi
mkdir -p "$OUT_DIR"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo none)"
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

LDFLAGS="-s -w \
-X 'main.version=${VERSION}' \
-X 'main.commit=${COMMIT}' \
-X 'main.date=${DATE}'"

# GOOS/GOARCH pairs to build. Covers macOS, Linux, and Windows on both
# amd64 and arm64, which is the practical "all platforms" set for a
# database dump CLI.
PLATFORMS=(
	"darwin/amd64"
	"darwin/arm64"
	"linux/amd64"
	"linux/arm64"
	"windows/amd64"
	"windows/arm64"
)

if [[ "$LOCAL_ONLY" == true ]]; then
	PLATFORMS=("$(go env GOOS)/$(go env GOARCH)")
fi

echo "dbdump build: version=${VERSION} commit=${COMMIT} date=${DATE}"
echo "targets: ${PLATFORMS[*]}"
echo

CHECKSUM_FILE="$OUT_DIR/checksums.txt"
: >"$CHECKSUM_FILE"

sha256_of() {
	if command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | awk '{print $1}'
	else
		sha256sum "$1" | awk '{print $1}'
	fi
}

for platform in "${PLATFORMS[@]}"; do
	os="${platform%/*}"
	arch="${platform#*/}"

	ext=""
	[[ "$os" == "windows" ]] && ext=".exe"

	out_name="${BIN_NAME}_${VERSION}_${os}_${arch}${ext}"
	out_path="$OUT_DIR/$out_name"

	printf 'building %-22s -> %s\n' "$platform" "$out_name"

	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build \
		-trimpath \
		-ldflags "$LDFLAGS" \
		-o "$out_path" \
		"./cmd/${BIN_NAME}"

	(cd "$OUT_DIR" && sha256_of "$out_name") | sed "s|\$| *${out_name}|" >>"$CHECKSUM_FILE"

	if [[ "$MAKE_ARCHIVES" == true ]]; then
		archive_base="${BIN_NAME}_${VERSION}_${os}_${arch}"
		if [[ "$os" == "windows" ]]; then
			(cd "$OUT_DIR" && zip -q "${archive_base}.zip" "$out_name" && rm -f "$out_name")
		else
			(cd "$OUT_DIR" && tar -czf "${archive_base}.tar.gz" "$out_name" && rm -f "$out_name")
		fi
	fi
done

echo
echo "done -> $OUT_DIR/"
ls -la "$OUT_DIR"
