BASE ?= origin/main
export BASE FOCUS

.PHONY: lint lint-readmes lint-modules report-modules check-mutations
lint: lint-readmes lint-modules

lint-readmes:
	ruby scripts/check_readmes.rb

report-modules:
	go run ./cmd/modcheck -focus "$$FOCUS"

lint-modules:
	go run ./cmd/modcheck -base "$$BASE"

check-mutations:
	ruby scripts/check_mutations_test.rb
	ruby scripts/check_detector.rb
	ruby scripts/check_mutations.rb
