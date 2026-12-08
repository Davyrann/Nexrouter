.PHONY: dev build-web sync-web build build-go test clean

BINARY ?= nexroute
ifeq ($(OS),Windows_NT)
	BINARY := nexroute.exe
endif

dev:
	go run ./cmd/nexroute

build-web:
	cd web && npm install && npm run build

sync-web:
	rm -rf internal/web/dist && mkdir -p internal/web/dist && cp -r web/dist/* internal/web/dist/

build: build-web sync-web build-go

build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/nexroute

test:
	CGO_ENABLED=0 go test -v ./...

clean:
	rm -f nexroute nexroute.exe
