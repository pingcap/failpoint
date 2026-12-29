### Makefile for failpoint-ctl

LDFLAGS += -X "github.com/pingcap/failpoint/failpoint-ctl/version.releaseVersion=$(shell git describe --tags --dirty="-dev" --always)"
LDFLAGS += -X "github.com/pingcap/failpoint/failpoint-ctl/version.buildTS=$(shell date -u '+%Y-%m-%d %I:%M:%S')"
LDFLAGS += -X "github.com/pingcap/failpoint/failpoint-ctl/version.gitHash=$(shell git rev-parse HEAD)"
LDFLAGS += -X "github.com/pingcap/failpoint/failpoint-ctl/version.gitBranch=$(shell git rev-parse --abbrev-ref HEAD)"
LDFLAGS += -X "github.com/pingcap/failpoint/failpoint-ctl/version.goVersion=$(shell go version)"

FAILPOINT_CTL_BIN := bin/failpoint-ctl
FAILPOINT_TOOLEXEC_BIN := bin/failpoint-toolexec

GO        := GO111MODULE=on go
GOBUILD   := GO111MODULE=on CGO_ENABLED=0 $(GO) build
GOTEST    := GO111MODULE=on GO_FAILPOINTS="failpoint-env1=return(10);failpoint-env2=return(true)" CGO_ENABLED=1 $(GO) test -p 4

ARCH      := "`uname -s`"
LINUX     := "Linux"
MAC       := "Darwin"

RACE_FLAG =
ifeq ("$(WITH_RACE)", "1")
	RACE_FLAG = -race
	GOBUILD   = GOPATH=$(GOPATH) CGO_ENABLED=1 $(GO) build
endif

.PHONY: build checksuccess test cover upload-cover gotest check-static

default: build checksuccess

build:
	$(GOBUILD) $(RACE_FLAG) -ldflags '$(LDFLAGS)' -o $(FAILPOINT_CTL_BIN) failpoint-ctl/main.go
	$(GOBUILD) $(RACE_FLAG) -ldflags '$(LDFLAGS)' -o $(FAILPOINT_TOOLEXEC_BIN) failpoint-toolexec/main.go

checksuccess:
	@if [ -f $(FAILPOINT_CTL_BIN) ]; \
	then \
		echo "failpoint-ctl build successfully :-) !" ; \
	fi
	@if [ -f $(FAILPOINT_TOOLEXEC_BIN) ]; \
	then \
		echo "failpoint-toolexec build successfully :-) !" ; \
	fi

test: gotest check-static

GO_SOURCES := find . \( -name .git -o -name vendor \) -prune -o -type f -name '*.go'
RUN_LINTER := env GOWORK=off $(GO) run -mod=readonly -modfile=tools/go.mod

check-static:
	@ echo "----------- static check  ---------------"
	@unformatted=$$($(GO_SOURCES) -exec gofmt -l {} +) || exit 1; \
		if [ -n "$$unformatted" ]; then echo "Run gofmt -w on these files"; echo "$$unformatted"; exit 1; fi
	$(GO_SOURCES) -exec $(RUN_LINTER) github.com/client9/misspell/cmd/misspell -error {} +
	$(RUN_LINTER) github.com/gordonklaus/ineffassign ./...

gotest:
	@ echo "----------- go test ---------------"
	$(GOTEST) -covermode=atomic -coverprofile=coverage.txt -coverpkg=./... -v $$(go list ./... | grep -v examples)

test-examples:
	@ echo "----------- go test examples ---------------"
	$(GO) run failpoint-ctl/main.go enable ./examples
	$(GOTEST) -covermode=atomic -coverprofile=coverage.txt -coverpkg=./... -v ./examples/...
	$(GO) run failpoint-ctl/main.go disable ./examples

test-examples-toolexec: build
	@ echo "----------- go test examples using toolexec ---------------"
	GOCACHE=/tmp/failpoint-cache $(GOTEST) -covermode=atomic -coverprofile=coverage.txt -coverpkg=./... -toolexec="$(PWD)/bin/failpoint-toolexec" -v ./examples/...
