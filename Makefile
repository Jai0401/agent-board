.PHONY: build-ui build test vet clean

build-ui:
	cd web && npm run build && touch ../internal/ui/dist/.gitkeep

build: build-ui
	go build -o bin/agent-board ./cmd/agent-board

test:
	go test -race -count=1 ./...
	cd web && npm run typecheck && npm test

vet:
	go vet ./...

clean:
	rm -rf bin internal/ui/dist/*
	touch internal/ui/dist/.gitkeep
