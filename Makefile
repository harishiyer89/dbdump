.PHONY: build build-all build-archives clean test vet tidy run

# Build a binary for the host OS/arch into ./dist
build:
	@scripts/build.sh --local

# Cross-compile for every supported platform into ./dist
build-all:
	@scripts/build.sh

# Cross-compile and package each binary into a release archive
build-archives:
	@scripts/build.sh --archive

clean:
	@rm -rf dist

test:
	@go test ./...

vet:
	@go vet ./...

tidy:
	@go mod tidy

run:
	@go run ./cmd/dbdump $(ARGS)
