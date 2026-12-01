.PHONY: fmt vet test build

fmt:
	gofmt -l -w .

vet:
	go vet ./...

# -race needs cgo (a C compiler). If gcc is absent, fall back to plain tests
# and say so; install gcc (e.g. build-essential) to get the race detector.
test:
	@if command -v gcc >/dev/null 2>&1; then \
		CGO_ENABLED=1 go test -race ./...; \
	else \
		echo "NOTE: gcc not found; running without -race (install gcc to enable it)"; \
		go test ./...; \
	fi

build:
	go build ./...
