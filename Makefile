GO := $(CURDIR)/.tools/go/bin/go
GOPATH := $(CURDIR)/.tools/gopath
GOCACHE := $(CURDIR)/.tools/gocache
export GOPATH
export GOCACHE

APP_NAME := bmc-redfish-viewer
TUI_NAME := bmc-redfish-tui
DIST_DIR := $(CURDIR)/dist
LDFLAGS := -s -w
LINUX_TAGS := -tags novulkan

.PHONY: all build build-windows build-darwin build-tui build-tui-windows build-tui-darwin run run-tui test vet clean

all: test build

test:
	$(GO) test $(LINUX_TAGS) -race -v ./...

vet:
	$(GO) vet $(LINUX_TAGS) ./...

build:
	@mkdir -p $(DIST_DIR)
	$(GO) build $(LINUX_TAGS) -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME) ./cmd/bmc-redfish-viewer

build-windows:
	@mkdir -p $(DIST_DIR)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS) -H windowsgui" -o $(DIST_DIR)/$(APP_NAME)-windows-amd64.exe ./cmd/bmc-redfish-viewer

build-darwin:
	@mkdir -p $(DIST_DIR)
	GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(APP_NAME)-darwin-arm64 ./cmd/bmc-redfish-viewer

build-tui:
	@mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(TUI_NAME) ./cmd/bmc-redfish-tui

build-tui-windows:
	@mkdir -p $(DIST_DIR)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(TUI_NAME)-windows-amd64.exe ./cmd/bmc-redfish-tui

build-tui-darwin:
	@mkdir -p $(DIST_DIR)
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/$(TUI_NAME)-darwin-arm64 ./cmd/bmc-redfish-tui

run:
	$(GO) run $(LINUX_TAGS) ./cmd/bmc-redfish-viewer

run-tui:
	$(GO) run ./cmd/bmc-redfish-tui

clean:
	rm -rf $(DIST_DIR)
