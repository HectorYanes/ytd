BINARY  := ytd
CMD     := ./cmd/ytd
BUILD   := build
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Cross-compiled release binaries land in build/, which git ignores.
PLATFORMS := linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: all build test vet fmt clean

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

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

clean:
	rm -rf $(BUILD)
