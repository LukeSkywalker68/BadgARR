VERSION ?= 0.0.0-dev
LDFLAGS := -s -w -X main.version=$(VERSION)
PLATFORMS := darwin/arm64 freebsd/amd64 freebsd/arm64 linux/amd64 linux/arm64

.PHONY: build test dist clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o silo-plugin-nuvio-badges .

test:
	go vet ./...
	go test ./...

# dist builds plugin-<os>-<arch> binaries, the naming Silo catalogs use.
dist:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "building $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o dist/plugin-$$os-$$arch . || exit 1; \
	done
	@cd dist && shasum -a 256 plugin-* > checksums.txt

clean:
	rm -rf dist silo-plugin-nuvio-badges
