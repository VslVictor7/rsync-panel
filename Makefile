.PHONY: run generate generate-db check

run:
	docker compose up --build

generate:
	cd backend && go run ./cmd/server -openapi > openapi.json
	cd frontend && npm run generate

generate-db:
	cd backend && sqlc generate

check:
	cd backend && go vet ./...
	cd frontend && npm run lint && npm run build
