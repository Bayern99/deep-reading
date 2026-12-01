.PHONY: build test race vet check cross-build browser-self-check browser

VERSION ?= $(shell cat VERSION)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS ?= -s -w -X deepread/internal/export.BuildVersion=$(VERSION) -X deepread/internal/export.BuildCommit=$(COMMIT)

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/deepread ./cmd/deepread

test:
	CGO_ENABLED=0 go test -count=1 ./...

race:
	go test -race -count=1 ./...

vet:
	CGO_ENABLED=0 go vet ./...

check: vet test race
	python3 scripts/check_distribution.py --staged

browser-self-check:
	python3 scripts/verify_browser.py --self-check

# Optional Headless Chrome acceptance pass over original synthetic fixtures.
# Never part of `make check`: no browser is required to build or test deepread.
browser:
	go run ./internal/testkit/synthbook -o dist/synth
	python3 scripts/verify_browser.py --html dist/synth/export/translated.html --html dist/synth/export/original.html --html dist/synth/export/bilingual.html --html dist/synth/export/nojs.html --no-js

cross-build:
	mkdir -p dist
	GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/deepread-darwin-arm64 ./cmd/deepread
	GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/deepread-linux-amd64 ./cmd/deepread
	GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/deepread-linux-arm64 ./cmd/deepread
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/deepread-windows-amd64.exe ./cmd/deepread
