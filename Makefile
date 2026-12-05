VERSION ?= 0.6.0
BIN     := bin/novalct
LDFLAGS := -s -w -X github.com/novalct-linux/novalct/internal/cli.Version=$(VERSION)

.PHONY: all build test clean deb rpm arch packages demo-gui

all: build

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/novalct

test:
	go test -v ./...

deb: build
	chmod +x packaging/deb/build-deb.sh
	VERSION=$(VERSION) ./packaging/deb/build-deb.sh

rpm: build
	mkdir -p dist
	VERSION=$(VERSION) go run github.com/goreleaser/nfpm/v2/cmd/nfpm@latest package -f packaging/nfpm.yaml -p rpm -t dist/

arch: build
	mkdir -p dist
	VERSION=$(VERSION) go run github.com/goreleaser/nfpm/v2/cmd/nfpm@latest package -f packaging/nfpm.yaml -p archlinux -t dist/

packages: deb rpm arch
	ls -lh dist/

demo-gui: build
	./$(BIN) gui --demo

clean:
	rm -rf bin dist
