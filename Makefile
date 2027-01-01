PLATFORM := $(shell go env GOOS)_$(shell go env GOARCH)
BINARY := minimal-spoolman-materials_$(PLATFORM)$(shell go env GOEXE)

.PHONY: build test
build:
	npm --prefix ui run build
	go build -trimpath -o dist/$(BINARY) .
	cp LICENSE dist/
	cd dist && shasum -a 256 module.yaml LICENSE $(BINARY) ui/*.js ui/locales/*.json > checksums.txt

test:
	go test -race ./...
	npm --prefix ui test
