BASE ?= origin/main
export BASE

.PHONY: lint lint-readmes lint-modules report-modules
lint: lint-readmes lint-modules

lint-readmes:
	ruby scripts/check_readmes.rb

report-modules:
	go run ./cmd/modcheck

lint-modules:
	go run ./cmd/modcheck -base "$$BASE"
