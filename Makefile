.PHONY: build run test race vet fmt-check clean

build:
	mkdir -p bin
	go build -trimpath -o bin/streamforge ./cmd/streamforge

run:
	go run ./cmd/streamforge

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

clean:
	rm -rf bin coverage.out coverage.html
