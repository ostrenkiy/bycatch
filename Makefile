# Bycatch — build and verification targets. Everything here runs offline once modules are cached.

BIN      := bin/bycatch
PKG      := ./cmd/bycatch
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X github.com/ostrenkiy/bycatch/internal/cli.Version=$(VERSION)
GOFLAGS  := -trimpath
export CGO_ENABLED := 0

.PHONY: build test unit scenario eval bench cross vet fmt check clean plugin

build:            ## build the binary for this machine into bin/
	go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o $(BIN) $(PKG)

vet:
	go vet ./...

fmt:              ## fail if any file is not gofmt-clean
	@test -z "$$(gofmt -l .)" || (gofmt -l . && echo 'run gofmt -w on the files above' && exit 1)

unit:             ## unit tests (fast; no built binary needed)
	go test ./internal/... ./release/...

scenario:         ## the seven acceptance scenarios and the concurrency test, both modes
	go test ./test/scenario/... -count=1

eval:             ## duplicate-check eval: prints recall and false-positive rate
	go test ./internal/rank/... -run 'TestDuplicateEval' -count=1 -v

bench:            ## 10,000-task store: median wall time of prime, ready, claim --next
	go test ./test/bench/... -run 'TestLatency' -count=1 -v

test: vet fmt unit scenario  ## everything except the benchmark

cross:            ## one static binary per target, no CGO
	@for t in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; [ "$$os" = windows ] && ext=.exe; \
	  GOOS=$$os GOARCH=$$arch go build $(GOFLAGS) -ldflags '$(LDFLAGS)' -o dist/bycatch-$$os-$$arch$$ext $(PKG) \
	    && echo "built dist/bycatch-$$os-$$arch$$ext" || exit 1; \
	done

plugin:           ## regenerate the installable Claude Code plugin tree from the embedded templates
	go run ./internal/setup/gen plugin

check: test cross eval bench  ## the full final check

clean:
	rm -rf bin dist
