# BadgARR Silo plug-in. Run from plugin/; the Go module is the repository's.
# The page is embedded from ui/ (built from ../web by Vite).
VERSION ?= 0.0.0-dev
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := darwin/arm64 freebsd/amd64 freebsd/arm64 linux/amd64 linux/arm64

.PHONY: build test dist catalog-manifest clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o silo-plugin-badgarr .

test:
	go vet .
	go test -race .

# dist builds plugin-<os>-<arch> binaries, the naming Silo catalogs use.
dist:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "building $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o dist/plugin-$$os-$$arch . || exit 1; \
	done
	@cd dist && shasum -a 256 plugin-* > checksums.txt

# catalog-manifest prints the manifest as a Silo plugin repository index
# carries it (the release workflow uses it).
catalog-manifest:
	@go run -ldflags "-X main.version=$(VERSION)" . catalog-manifest

clean:
	rm -rf dist silo-plugin-badgarr
