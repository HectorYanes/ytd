BINARY  := ytd
CMD     := ./cmd/ytd
BUILD   := build
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Cross-compiled release binaries land in build/, which git ignores.
PLATFORMS := linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: all build bundle test vet fmt clean

all: build

build:
	@mkdir -p $(BUILD)
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; \
		arch=$${platform#*/}; \
		ext=""; \
		if [ "$$os" = windows ]; then ext=".exe"; fi; \
		out="$(BUILD)/$(BINARY)-$$os-$$arch$$ext"; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
			-ldflags "$(LDFLAGS)" -o "$$out" $(CMD) || exit 1; \
	done

# The composite bundle: ytd plus the yt-dlp and deno it would otherwise
# download on first run. Assets are cached in build/.assets, verified against
# the checksums their releases publish.
bundle: build
	go run ./cmd/bundle -build $(BUILD) -cache $(BUILD)/.assets -platforms "$(PLATFORMS)"

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

clean:
	rm -rf $(BUILD)
