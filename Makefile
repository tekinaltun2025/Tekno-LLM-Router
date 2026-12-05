GO ?= go
VERSION ?= 0.1.0-dev
LDFLAGS := -s -w -X main.Version=$(VERSION)

.PHONY: all build test vet race clean cross deploy-laptop deploy-hook

all: build test

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o llm-router ./cmd/llm-router
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o llm-router-connect ./cmd/llm-router-connect
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o claude-bridge ./cmd/claude-bridge

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

race:
	$(GO) test -race ./...

clean:
	rm -rf dist llm-router llm-router-connect claude-bridge

deploy-laptop:
	./scripts/deploy-laptop.sh

deploy-hook:
	./scripts/install-git-hook.sh

cross:
	mkdir -p dist
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-linux-amd64 ./cmd/llm-router
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-connect-linux-amd64 ./cmd/llm-router-connect
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-linux-arm64 ./cmd/llm-router
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-connect-linux-arm64 ./cmd/llm-router-connect
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-windows-amd64.exe ./cmd/llm-router
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-connect-windows-amd64.exe ./cmd/llm-router-connect
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-darwin-arm64 ./cmd/llm-router
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-connect-darwin-arm64 ./cmd/llm-router-connect
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-darwin-amd64 ./cmd/llm-router
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/llm-router-connect-darwin-amd64 ./cmd/llm-router-connect
	sha256sum dist/* > dist/SHA256SUMS.txt