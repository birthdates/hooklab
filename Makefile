BINARY := hooklab
VERSION ?= v0.1.0
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build run test bench vet clean

all: build

build:
	CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/hooklab

run: build
	./$(BINARY) serve --port 8787 --data ./hooklab-data.json

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

bench:
	go test -bench=. -benchmem ./...

clean:
	rm -f $(BINARY) hooklab-data.json hooklab-data.json.tmp
	rm -rf dist/
