NAME := fount-workloads
BINARY := build/$(NAME)

.PHONY: all build check clean fmt-check test vet

all: check build

build:
	go build -mod=readonly -trimpath -o $(BINARY) ./cmd/$(NAME)

test:
	go test -race ./...

vet:
	go vet ./...

fmt-check:
	@set -e; files=$$(gofmt -l cmd internal); \
	if test -n "$$files"; then echo "$$files"; exit 1; fi

check: fmt-check vet test

clean:
	$(RM) $(BINARY)
