.PHONY: check test fmt vet

check: fmt vet test

test:
	go test -race ./...

fmt:
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then echo "unformatted files:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...
