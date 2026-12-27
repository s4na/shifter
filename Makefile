BASE ?= origin/main
export BASE FOCUS

.PHONY: lint lint-readmes lint-modules report-modules
lint: lint-readmes lint-modules

lint-readmes:
	ruby scripts/check_readmes.rb

report-modules:
	go run ./cmd/modcheck -focus "$$FOCUS"

lint-modules:
	go run ./cmd/modcheck -base "$$BASE"
