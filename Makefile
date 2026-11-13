.PHONY: build gen check-gen test run2 accept

build:
	./scripts/build.sh

gen:
	./scripts/gen.sh

check-gen:
	./scripts/check-gen.sh

test:
	./scripts/test.sh

run2:
	./scripts/run2.sh

accept:
	./scripts/accept.sh
