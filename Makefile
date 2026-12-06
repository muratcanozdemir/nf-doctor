GOLANGCI_VERSION := v2.15.0
GORELEASER_VERSION := v2.20.4

.PHONY: build test fix lint snapshot check apidoc
build:
	CGO_ENABLED=0 go build -trimpath -o .work/nf-doctor ./cmd/nf-doctor
test:
	go test -race -count=1 ./...
fix:
	go fix ./...
lint:
	go fix -diff ./...
	go vet ./...
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run
snapshot:
	go run github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION) release --snapshot --clean
check: lint test build
apidoc:
	go run ./internal/cmd/apidoc
