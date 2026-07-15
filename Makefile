BINARY    := rca-agent
BINDIR    := bin
IMAGE_TAG ?= rca-agent:dev

.PHONY: all build test vet lint clean docker

all: vet test build

build:
	go build -o $(BINDIR)/$(BINARY) .

test:
	go test -race ./...

vet:
	go vet ./...

lint:
	staticcheck ./... 2>/dev/null || echo "staticcheck not installed"

docker:
	docker build -t $(IMAGE_TAG) .

clean:
	rm -rf $(BINDIR)
