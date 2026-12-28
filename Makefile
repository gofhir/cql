# check is what has to pass before a change is done: the same as CI, plus the
# zones CI does not run and the oracle mutations of the open increments.
# make install-hooks makes git ask for it before a push.
# references reruns the reference engines in Docker; it is separate because it
# needs Docker and the harness's dependencies (internal/referenceharness/README.md).

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
ZONES := UTC America/Santiago Asia/Kathmandu Pacific/Kiritimati Pacific/Midway Australia/Lord_Howe

.PHONY: check check-steps fmt lint test zones mutations mutations-affected references references-write conformance-provenance evidence install-hooks

# It runs on a copy of the content as it is at the start, so editing may go on,
# and records what passed, which the pre-push hook asks for.
check:
	@sh scripts/checked.sh run

# check-steps is check's own: checked.sh runs it on a copy of the content.
check-steps: fmt lint test zones mutations

install-hooks:
	git config core.hooksPath scripts/hooks

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi

lint:
	$(GOLANGCI_LINT) run ./...

test:
	go test -race -count=1 ./...

zones:
	@for z in $(ZONES); do echo "TZ=$$z"; TZ=$$z go test -count=1 ./... >/dev/null || exit 1; done

# mutations runs every script, several at once (MUTATION_JOBS; see the runner).
mutations:
	python3 -I scripts/run-mutations.py

# mutations-affected is for the development cycle: only the scripts that the
# changes since main affect, all of them when in doubt.
mutations-affected:
	python3 -I scripts/mutations-affected.py

# conformance-provenance needs network: it compares conformance/testdata/SOURCE.tsv
# with the git tree of cqframework/cql-tests at the recorded commit, and runs the
# mutation only that comparison can catch.
conformance-provenance:
	sh scripts/conformance-provenance.sh check
	CQL_MUTATIONS_NETWORK=1 sh scripts/mutations/002-adr.sh

# evidence writes docs/evidence/<date>.md, the report increment records link.
evidence:
	sh scripts/evidence.sh

# references regenerates every reference file twice with Docker and checks the
# two runs are identical; references-write also copies them to testdata. The
# mutation that needs it runs here, not in make mutations. The inventory of plan
# 028 is a record frozen at that bump, so its mutations (CQL_MUTATIONS_INVENTORY=1)
# ran when 028 closed and run in no target: a later reference change outdates it.
references:
	sh scripts/references.sh check
	CQL_MUTATIONS_DOCKER=1 sh scripts/mutations/007-references.sh
	CQL_MUTATIONS_DOCKER=1 sh scripts/mutations/028-reference-bump.sh

references-write:
	sh scripts/references.sh write
