.PHONY: test test-short test-ai build vet lint cardart clean

test:
	go test ./...

build:
	go build ./...

GO_LINTERS := bodyclose copyloopvar go-errorlint ineffassign nilerr prealloc shadow \
              unconvert usestdlibvars
LINT_TARGETS := lint-vet lint-wastedassign $(addprefix lint-,$(GO_LINTERS)) lint-errcheck lint-gocritic \
                lint-misspell lint-revive lint-staticcheck lint-unparam lint-deadcode lint-nilaway
GO_FILES = git grep --untracked -z -L '^// Code generated .*DO NOT EDIT\.' -- '*.go' ':!data' ':!docs' ':!web'

.PHONY: $(LINT_TARGETS)
lint:
	go fix ./...
	$(GO_FILES) | xargs -0 go tool goimports -w -local github.com/benprew/mage-go
	$(MAKE) -k -j1 $(LINT_TARGETS)

lint-vet:
	go vet ./...

lint-wastedassign:
	go vet -vettool="$$(go tool -n wastedassign)" ./...

$(addprefix lint-,$(GO_LINTERS)): lint-%:
	go tool $* ./...

lint-errcheck:
	go tool errcheck -ignoretests -exclude errcheck-excludes.txt ./...

lint-gocritic:
	go tool gocritic check -checkTests=false -enable='#diagnostic,#performance,#style' \
		-disable=ifElseChain,hugeParam,rangeValCopy,commentedOutCode ./...

lint-misspell:
	$(GO_FILES) ':!pkg/mage/doc.go' | xargs -0 go tool misspell -source go -error

lint-revive:
	go tool revive -config revive.toml -exclude ./pkg/mage/doc.go -formatter stylish -set_exit_status ./...

lint-staticcheck:
	go tool staticcheck ./...

lint-unparam:
	go tool unparam ./cmd/... ./internal/... ./pkg/...

# Python calls the cgo exports directly. Give deadcode a Go reference to each entry point.
lint-deadcode:
	@set -eu; \
	files=$$(go list -compiled -f '{{range .CompiledGoFiles}}{{println .}}{{end}}' ./cmd/pylib); \
	roots=$$(mktemp cmd/pylib/zz_deadcode_XXXXXX.go); \
	trap 'rm -f "$$roots"' EXIT; \
	( cd cmd/pylib; \
	  printf '//go:build deadcode\n\npackage main\n\nvar deadcodeExports = []any{\n'; \
	  printf '%s\n' "$$files" | while IFS= read -r file; do \
	    awk '$$1 == "//go:cgo_export_static" { print $$2 "," }' "$$file"; \
	  done; \
	  echo '}'; \
	) > "$$roots"; \
	go tool deadcode -test -tags=deadcode ./...

lint-nilaway:
	go tool nilaway -exclude-test-files ./...

cardart:
	go build -o cardart ./cmd/cardart/

clean:
	go clean ./...
	rm -f tui server cardgen fetchset genset cardart
	rm -f coverage.html coverage.out *.coverprofile
