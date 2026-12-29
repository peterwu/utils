# Build, test, and install the utility programs.

PREFIX ?= /usr/local
DESTDIR ?=
GO ?= go

.PHONY: all build build-vimcat build-llamactl build-dotsync install \
	install-vimcat install-llamactl install-dotsync test lint vet fmt \
	width check-cross clean

all: build

build: build-vimcat build-llamactl build-dotsync

build-vimcat:
	$(GO) build -o bin/vimcat ./cmd/vimcat

build-llamactl:
	$(GO) build -o bin/llamactl ./cmd/llamactl

build-dotsync:
	$(GO) build -o bin/dotsync ./cmd/dotsync

install: install-vimcat install-llamactl install-dotsync

install-vimcat: build-vimcat
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 bin/vimcat $(DESTDIR)$(PREFIX)/bin/vimcat

install-llamactl: build-llamactl
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 bin/llamactl $(DESTDIR)$(PREFIX)/bin/llamactl
	install -d $(DESTDIR)$(PREFIX)/share/bash-completion/completions
	install -m 644 internal/llamactl/llamactl.bash \
		$(DESTDIR)$(PREFIX)/share/bash-completion/completions/llamactl.bash

install-dotsync: build-dotsync
	install -d $(DESTDIR)$(PREFIX)/bin
	install -m 755 bin/dotsync $(DESTDIR)$(PREFIX)/bin/dotsync
	install -d $(DESTDIR)$(PREFIX)/share/bash-completion/completions
	install -m 644 internal/dotsync/dotsync.bash \
		$(DESTDIR)$(PREFIX)/share/bash-completion/completions/dotsync.bash

test:
	$(GO) test ./...

lint: vet fmt width

vet:
	$(GO) vet ./...

fmt:
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then \
		echo "$$files"; exit 1; fi

# Fail if any Go source or this Makefile exceeds the 80-column limit
# from AGENTS.md (a tab counts as 4 spaces).
width:
	@fail=0; for f in $$(git ls-files '*.go' Makefile); do \
		out=$$(awk '{ l=$$0; gsub(/\t/, "    ", l); \
			if (length(l) > 80) print FILENAME ":" FNR }' "$$f"); \
		if [ -n "$$out" ]; then echo "$$out"; fail=1; fi; \
	done; exit $$fail

# Compile for every supported platform without running anything.
check-cross:
	GOOS=linux GOARCH=amd64 $(GO) build ./...
	GOOS=darwin GOARCH=arm64 $(GO) build ./...

clean:
	rm -rf bin
