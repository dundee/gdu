NAME := gdu
MAJOR_VER := v6
PACKAGE := github.com/dundee/$(NAME)/$(MAJOR_VER)
CMD_GDU := cmd/gdu
VERSION := $(shell git describe --tags 2>/dev/null)
NAMEVER := $(NAME)-$(subst v,,$(VERSION))
DATE := $(shell date +'%Y-%m-%d')
GO := go
# The PGO profile stays out of cmd/gdu: there, go test would apply it to the
# test of cmd/gdu only (-pgo=auto), and a coverage build of ./... then links
# a package built with and without it ("fingerprint mismatch"). So every
# release build names it.
PGO := -pgo=default.pgo
GOFLAGS ?= -buildmode=pie -trimpath -mod=readonly -modcacherw $(PGO)
GOFLAGS_STATIC ?= -trimpath -mod=readonly -modcacherw $(PGO)
# every release binary: PGO, and no paths of the build machine in it
GOFLAGS_RELEASE ?= -trimpath -mod=readonly -modcacherw $(PGO)
LDFLAGS := -s -w -extldflags '-static' \
	-X '$(PACKAGE)/build.Version=$(VERSION)' \
	-X '$(PACKAGE)/build.User=$(shell id -u -n)' \
	-X '$(PACKAGE)/build.Time=$(shell LC_ALL=en_US.UTF-8 date)'
# Only binaries attached to GitHub releases may replace themselves (--self-update).
LDFLAGS_RELEASE := $(LDFLAGS) -X '$(PACKAGE)/build.SelfUpdate=true'
TAR := tar
ifeq ($(shell uname -s),Darwin)
	TAR := gtar # brew install gnu-tar
endif

all: clean tarball build-all build-docker man clean-uncompressed-dist shasums

run:
	go run $(PACKAGE)/$(CMD_GDU)

check: lint test test-web

vendor: go.mod go.sum
	go mod vendor

tarball: vendor
	-mkdir dist
	$(TAR) czf dist/$(NAMEVER).tgz --transform "s,^,$(NAMEVER)/," --anchored --exclude dist --exclude test_dir --exclude coverage.txt --exclude internal/webui/frontend/node_modules *

build:
	@echo "Version: " $(VERSION)
	mkdir -p dist
	GOFLAGS="$(GOFLAGS)" CGO_ENABLED=0 $(GO) build -ldflags="$(LDFLAGS)" -o dist/$(NAME) $(PACKAGE)/$(CMD_GDU)

build-static:
	@echo "Version: " $(VERSION)
	mkdir -p dist
	GOFLAGS="$(GOFLAGS_STATIC)" CGO_ENABLED=0 $(GO) build -ldflags="$(LDFLAGS)" -o dist/$(NAME) $(PACKAGE)/$(CMD_GDU)

# build-web compiles and minifies the React web UI into internal/webui/dist, which is
# committed and embedded into the binary. Requires Node.js. Pure-Go builds
# (build/build-static/build-all) do not need this; they use the committed dist.
build-web:
	cd internal/webui/frontend && npm ci && npm run build

build-docker:
	@echo "Version: " $(VERSION)
	docker build . --tag ghcr.io/dundee/gdu:$(VERSION)

build-all: export GOFLAGS = $(GOFLAGS_RELEASE)
build-all:
	@echo "Version: " $(VERSION)
	-mkdir dist
	CGO_ENABLED=0 gox \
		-os="darwin" \
		-arch="amd64 arm64" \
		-output="dist/gdu_{{.OS}}_{{.Arch}}" \
		-ldflags="$(LDFLAGS_RELEASE)" \
		$(PACKAGE)/$(CMD_GDU)

	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_windows_amd64.exe $(PACKAGE)/$(CMD_GDU)
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_windows_arm64.exe $(PACKAGE)/$(CMD_GDU)

	CGO_ENABLED=0 gox \
		-os="linux freebsd netbsd openbsd" \
		-output="dist/gdu_{{.OS}}_{{.Arch}}" \
		-ldflags="$(LDFLAGS_RELEASE)" \
		$(PACKAGE)/$(CMD_GDU)

	GOFLAGS="-buildmode=pie $(GOFLAGS_RELEASE)" CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_amd64 $(PACKAGE)/$(CMD_GDU)
	GOFLAGS="$(GOFLAGS_STATIC)" CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_amd64_static $(PACKAGE)/$(CMD_GDU)

	CGO_ENABLED=0 GOOS=linux GOARM=5 GOARCH=arm $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_armv5l $(PACKAGE)/$(CMD_GDU)
	CGO_ENABLED=0 GOOS=linux GOARM=6 GOARCH=arm $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_armv6l $(PACKAGE)/$(CMD_GDU)
	CGO_ENABLED=0 GOOS=linux GOARM=7 GOARCH=arm $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_armv7l $(PACKAGE)/$(CMD_GDU)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_linux_arm64 $(PACKAGE)/$(CMD_GDU)
	CGO_ENABLED=0 GOOS=android GOARCH=arm64 $(GO) build -ldflags="$(LDFLAGS_RELEASE)" -o dist/gdu_android_arm64 $(PACKAGE)/$(CMD_GDU)

	cd dist; for file in gdu_linux_* gdu_darwin_* gdu_netbsd_* gdu_openbsd_* gdu_freebsd_* gdu_android_*; do tar czf $$file.tgz $$file; done
	cd dist; for file in gdu_windows_*; do zip $$file.zip $$file; done

gdu.1: gdu.1.md
	sed 's/{{date}}/$(DATE)/g' gdu.1.md > gdu.1.date.md
	pandoc gdu.1.date.md -s -t man > gdu.1
	rm -f gdu.1.date.md

man: gdu.1
	cp gdu.1 dist
	cd dist; tar czf gdu.1.tgz gdu.1

show-man:
	sed 's/{{date}}/$(DATE)/g' gdu.1.md > gdu.1.date.md
	pandoc gdu.1.date.md -s -t man | man -l -

test:
	gotestsum

test-web:
	cd internal/webui/frontend && npm ci && npm test

coverage:
	gotestsum -- -race -coverprofile=coverage.txt -covermode=atomic ./...

coverage-html: coverage
	$(GO) tool cover -html=coverage.txt

gobench:
	$(GO) test -bench=. $(PACKAGE)/pkg/analyze

heap-profile:
	$(GO) tool pprof -web http://localhost:6060/debug/pprof/heap

pgo:
	wget -O cpu.pprof http://localhost:6060/debug/pprof/profile?seconds=30
	$(GO) tool pprof -proto cpu.pprof default.pgo > merged.pprof
	mv merged.pprof default.pgo

trace:
	wget -O trace.out http://localhost:6060/debug/pprof/trace?seconds=30
	gotraceui ./trace.out

profile:
	wget -O cpu.pprof http://localhost:6060/debug/pprof/profile?seconds=30
	$(GO) tool pprof -web cpu.pprof

benchmark:
	sudo cpupower frequency-set -g performance
	hyperfine -S --export-markdown=docs/benchmarks/bench-cold.md \
		--prepare 'sync; echo 3 | sudo tee /proc/sys/vm/drop_caches' \
		--ignore-failure \
		'dua ~' 'duc index ~' 'ncdu -0 -o /dev/null ~' \
		'diskus ~' 'du -hs ~' 'dust -d0 ~' 'pdu ~' \
		'gdu -npc ~' \
		'gdu -npc --db=tmp.badger ~' \
		'gdu -npc --db=tmp.db ~' \
		'GOMAXPROCS=80 gdu -npc ~'
	hyperfine -S --export-markdown=docs/benchmarks/bench-warm.md \
		--warmup 5 \
		--ignore-failure \
		'dua ~' 'duc index ~' 'ncdu -0 -o /dev/null ~' \
		'diskus ~' 'du -hs ~' 'dust -d0 ~' 'pdu ~' \
		'gdu -npc ~' \
		'gdu -npc --db=tmp.badger ~' \
		'gdu -npc --db=tmp.db ~' \
		'GOMAXPROCS=100 gdu -npc ~'
	hyperfine -S -M 1 --export-markdown=docs/benchmarks/bench-cold-big.md \
		--prepare 'sync; echo 3 | sudo tee /proc/sys/vm/drop_caches' \
		--ignore-failure \
		'dua /' \
		'diskus /' 'dust -d0 /' \
		'gdu -npc /' 'GOMAXPROCS=5 gdu -npc /'
	sudo cpupower frequency-set -g schedutil

benchmark-parameter-scan:
	sudo cpupower frequency-set -g performance
	hyperfine -S --export-markdown=docs/benchmarks/bench-cold-param-scan.md \
		--prepare 'sync; echo 3 | sudo tee /proc/sys/vm/drop_caches' \
		--ignore-failure \
		-P procs 1 120 -D 10 \
		'GOMAXPROCS={procs} gdu -npc ~'
	hyperfine -S --export-markdown=docs/benchmarks/bench-warm-param-scan.md \
		--warmup 5 \
		--ignore-failure \
 		-P procs 90 200 -D 10 \
		'GOMAXPROCS={procs} gdu -npc ~'
	hyperfine -S -M 1 --export-markdown=docs/benchmarks/bench-cold-big-param-scan.md \
		--prepare 'sync; echo 3 | sudo tee /proc/sys/vm/drop_caches' \
		--ignore-failure \
		-P procs 1 10 \
		'GOMAXPROCS={procs} gdu -npc /'
	sudo cpupower frequency-set -g schedutil

lint:
	golangci-lint run -c .golangci.yml

clean:
	$(GO) mod tidy
	-rm coverage.txt
	-rm -r test_dir
	-rm -r vendor
	-rm -r dist

clean-uncompressed-dist:
	find dist -type f -not -name '*.tgz' -not -name '*.zip' -delete

shasums:
	cp install.sh dist/
	cd dist; sha256sum * > sha256sums.txt
	cd dist; gpg --sign --armor --detach-sign sha256sums.txt

release:
	gh release create -t "gdu $(VERSION)" $(VERSION) ./dist/*

install-dev-dependencies:
	$(GO) install gotest.tools/gotestsum@latest
	$(GO) install github.com/mitchellh/gox@latest
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0

.PHONY: run build build-static build-all build-web check test test-web gobench benchmark coverage coverage-html clean clean-uncompressed-dist man show-man release dev-build
