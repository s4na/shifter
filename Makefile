BASE ?= origin/main
export BASE

.PHONY: lint-readmes
lint-readmes:
	ruby scripts/check_readmes.rb
