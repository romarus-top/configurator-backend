.PHONY: build gen check-gen test run2 accept scenarios smoke bench bench-scale ngp-edit webui webui-build

build:
	./scripts/build.sh

gen:
	./scripts/gen.sh

check-gen:
	./scripts/check-gen.sh

test:
	./scripts/test.sh
	python3 -m unittest discover -s tests/smoke -p 'test_*.py'

run2:
	./scripts/run2.sh

accept:
	./scripts/accept.sh

scenarios:
	./scripts/scenarios.sh

smoke:
	python3 tests/smoke/webui_smoke.py

bench:
	./scripts/bench.sh

bench-scale:
	go run ./tests/perf/scale $(ARGS)

ngp-edit:
	go run ./cmd/fakengp edit $(ARGS)

# Сборка React-консоли с пина consolem (api/PIN) в .run/webui/<пин>/; повтор на том же пине ничего не пересобирает.
webui-build:
	./scripts/webui-build.sh $(ARGS)

webui:
	python3 scripts/webui-proxy.py $(ARGS)
