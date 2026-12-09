GO ?= go
GOEXE := $(shell $(GO) env GOEXE)
BUILD_FLAGS := -buildvcs=false -trimpath

.PHONY: gen test build smoke check

gen:
	kitex -module example.com/backend-scaffold idl/demo.thrift

test:
	$(GO) test ./...

build:
	$(GO) build $(BUILD_FLAGS) -o gateway/bin/gateway$(GOEXE) ./gateway
	$(GO) build $(BUILD_FLAGS) -o services/demo/bin/demo$(GOEXE) ./services/demo/cmd
	$(GO) build $(BUILD_FLAGS) -o cmd/devtoken/bin/devtoken$(GOEXE) ./cmd/devtoken

smoke:
	$(GO) run ./scripts/smoke

check:
	$(GO) run ./scripts/check-architecture
	$(GO) vet ./...
