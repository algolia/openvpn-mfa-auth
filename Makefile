SHELL := bash
.ONESHELL:
.SHELLFLAGS := -eu -o pipefail -c
MAKEFLAGS += --warn-undefined-variables
MAKEFLAGS += --no-builtin-rules
UNAME_S := $(shell uname -s)
OSDESC := $(shell [ -f /etc/os-release ] && . /etc/os-release && echo $$ID)
ifeq ($(OSDESC),raspbian)
CGO := 1
else
CGO := 0
endif

INSTALL := install
CC := gcc
INC := -I. -I./build

SEC_CFLAGS := -D_FORTIFY_SOURCE=2 -fstack-protector-strong -D_GLIBCXX_ASSERTIONS -Wformat -Wformat-security -Werror=format-security
CFLAGS := -fPIC $(INC) -O3 -D_XOPEN_SOURCE=700 $(SEC_CFLAGS) -fomit-frame-pointer
LDFLAGS := -shared -fPIC -Wl,-O3 -Wl,--strip-all -Wl,--as-needed

DESTDIR :=
LIB_PREFIX := /usr/lib
PLUGIN_DIR := openvpn/plugins
BUILDDIR := build

GOPLUGIN_LDFLAGS := -ldflags '-s -w -extldflags "-static -O3 -fno-plt -flto=auto"'
GOPLUGIN_FLAGS := -trimpath -buildmode=pie -a $(GOPLUGIN_LDFLAGS)

ifeq ($(UNAME_S),Linux)
LIB_LDFLAGS := -ldflags '-s -w -extldflags -Wl,-soname,libopenvpn-mfa-auth.so'
CPLUGIN_LDFLAGS := $(LDFLAGS) -Wl,-soname,openvpn-plugin-mfa-auth.so
else
# MacOs X
LIB_LDFLAGS := -ldflags '-s -w -extldflags -Wl,-install_name,libopenvpn-mfa-auth.so'
CPLUGIN_LDFLAGS := $(LDFLAGS) -Wl,-install_name,openvpn-plugin-mfa-auth.so
endif
LIB_FLAGS := -trimpath -buildmode=c-shared $(LIB_LDFLAGS)

ifeq ($(UNAME_S),Linux)
CPLUGIN_TEST_LDFLAGS := -ldl
else
CPLUGIN_TEST_LDFLAGS :=
endif

PKG_SRC := $(shell ls pkg/*/*.go | grep -v "_test.go")
GO_SOURCES := $(shell ls pkg/*/*.go cmd/*/*.go lib/*.go) go.mod go.sum
PLUGIN_DEPS := $(BUILDDIR)/libopenvpn-mfa-auth.so $(BUILDDIR)/openvpn-plugin-mfa-auth.o openvpn-plugin.h

.PHONY: all
all: binary plugin

$(BUILDDIR):
	mkdir $(BUILDDIR)

$(BUILDDIR)/%.o: %.c | $(BUILDDIR)
	$(CC) $(CFLAGS) -c $< -o $@

# Build the plugin as a standalone binary
.PHONY: binary
binary: $(BUILDDIR)/openvpn-mfa-auth
$(BUILDDIR)/openvpn-mfa-auth: cmd/openvpn-mfa-auth/main.go $(PKG_SRC) | $(BUILDDIR)
	CGO_ENABLED=$(CGO) go build $(GOPLUGIN_FLAGS) -o $(BUILDDIR)/openvpn-mfa-auth cmd/openvpn-mfa-auth/main.go

# Build the openvpn-plugin-mfa-auth plugin (linked against the Go c-shared lib)
$(BUILDDIR)/openvpn-plugin-mfa-auth.so: $(PLUGIN_DEPS)
	$(CC) $(CPLUGIN_LDFLAGS) -o $(BUILDDIR)/openvpn-plugin-mfa-auth.so $(BUILDDIR)/openvpn-plugin-mfa-auth.o

# Build the openvpn-mfa-auth shared lib (Golang c-shared)
$(BUILDDIR)/libopenvpn-mfa-auth.so: lib/libopenvpn-mfa-auth.go $(PKG_SRC) | $(BUILDDIR)
	go build $(LIB_FLAGS) -o $(BUILDDIR)/libopenvpn-mfa-auth.so lib/libopenvpn-mfa-auth.go

# Build all shared libraries
.PHONY: plugin
plugin: $(BUILDDIR)/libopenvpn-mfa-auth.so $(BUILDDIR)/openvpn-plugin-mfa-auth.so

.PHONY: test
test: $(BUILDDIR)/cover.out test-c-plugin

.PHONY: test-c-plugin
test-c-plugin: $(BUILDDIR)/libopenvpn-mfa-auth.so testing/cplugin/control_file_test.c openvpn-plugin-mfa-auth.c
	$(CC) -I. -I./build -Wall -Wextra -Werror -o $(BUILDDIR)/cplugin-control-file-test testing/cplugin/control_file_test.c $(CPLUGIN_TEST_LDFLAGS)
	$(BUILDDIR)/cplugin-control-file-test

.PHONY: coverage
coverage: $(BUILDDIR)/coverage.html

# Run gobadge to update the README coverage badge after golang tests
.PHONY: badge
badge: $(BUILDDIR)/cover-badge.out
	if [ ! -f /tmp/gobadge ]; then \
		curl -sf https://gobinaries.com/github.com/AlexBeauchemin/gobadge@v0.3.0 | PREFIX=/tmp sh; \
	fi
	/tmp/gobadge -filename=$(BUILDDIR)/cover-badge.out

# Run tests that generates the cover.out
$(BUILDDIR)/cover.out: $(GO_SOURCES) | $(BUILDDIR)
	# Ensure tests wont fail because of crappy permissions
	chmod -R go-rwx testing/fixtures
	go test ./pkg/... ./cmd/... ./lib/... -v -cover -coverprofile=$(BUILDDIR)/cover.out -covermode=atomic -coverpkg=./pkg/...

# Creates the coverage.html
$(BUILDDIR)/coverage.html: $(BUILDDIR)/cover.out
	go tool cover -html=$(BUILDDIR)/cover.out -o $(BUILDDIR)/coverage.html

# Creates the cover-badgeout (needed for README badge link creation)
$(BUILDDIR)/cover-badge.out: $(BUILDDIR)/cover.out
	go tool cover -func=$(BUILDDIR)/cover.out -o=$(BUILDDIR)/cover-badge.out


# You'll need to install golangci-lint and cppcheck
# see https://github.com/danmar/cppcheck#packages
# https://github.com/golangci/golangci-lint#install-golangci-lint
ifeq ($(UNAME_S),Linux)
LINT_TARGETS := golang-lint cpp-lint gcc-analyzer
else
# gcc is clang on macOS and does not support -fanalyzer
LINT_TARGETS := golang-lint cpp-lint
endif

.PHONY: lint
lint: $(LINT_TARGETS)

.PHONY: golang-lint
golang-lint:
	golangci-lint run

.PHONY: cpp-lint
cpp-lint: $(BUILDDIR)/libopenvpn-mfa-auth.so
	cppcheck $(INC) --enable=all --disable=missingInclude --check-level=exhaustive --inline-suppr *.c

.PHONY: gcc-analyzer
gcc-analyzer: $(BUILDDIR)/libopenvpn-mfa-auth.so
	$(CC) $(CFLAGS) -Wall -Wextra -Wpedantic -Wshadow -Wconversion -Wformat=2 -fanalyzer -Werror -c openvpn-plugin-mfa-auth.c -o $(BUILDDIR)/openvpn-plugin-mfa-auth.analyzer.o

install: all
	mkdir -p $(DESTDIR)/$(LIB_PREFIX)/$(PLUGIN_DIR)
	mkdir -p $(DESTDIR)/etc/openvpn-mfa-auth/
	mkdir -p $(DESTDIR)/usr/include
	mkdir -p $(DESTDIR)/usr/bin
	$(INSTALL) -m755 $(BUILDDIR)/openvpn-mfa-auth $(DESTDIR)/usr/bin/
	$(INSTALL) -m644 $(BUILDDIR)/libopenvpn-mfa-auth.so $(DESTDIR)/$(LIB_PREFIX)/
	$(INSTALL) -m644 $(BUILDDIR)/libopenvpn-mfa-auth.h $(DESTDIR)/usr/include/
	$(INSTALL) -m644 $(BUILDDIR)/openvpn-plugin-mfa-auth.so $(DESTDIR)/$(LIB_PREFIX)/$(PLUGIN_DIR)/
	if [ ! -f $(DESTDIR)/etc/openvpn-mfa-auth/pinset.cfg ]; then \
		$(INSTALL) -m640 config/pinset.cfg $(DESTDIR)/etc/openvpn-mfa-auth/pinset.cfg; \
	else \
		chmod g-wx,o-rwx $(DESTDIR)/etc/openvpn-mfa-auth/pinset.cfg; \
	fi
	if [ ! -f $(DESTDIR)/etc/openvpn-mfa-auth/api.ini ]; then \
		$(INSTALL) -m640 config/api.ini.inc $(DESTDIR)/etc/openvpn-mfa-auth/api.ini; \
	else \
		chmod g-wx,o-rwx $(DESTDIR)/etc/openvpn-mfa-auth/api.ini; \
	fi

.PHONY: clean
clean:
	rm -Rf $(BUILDDIR)
	rm -f testing/fixtures/validator/valid_control_file
	rm -f testing/fixtures/validator/invalid_control_file
	rm -f testing/fixtures/validator/control_file
