.PHONY: web lint lint-go lint-web test build-lambda swagger dev dev-db dev-api dev-web tf-init tf-plan tf-apply tf-destroy clean

LAMBDA_ARCH ?= arm64

web:
	cd web && npm install && npm run build

lint-go:
	@test -z "$$(gofmt -l .)" || (echo "Run gofmt on:" && gofmt -l . && exit 1)
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run; else echo "golangci-lint not installed locally (enforced in CircleCI)"; fi

lint-web:
	cd web && npm run lint

lint: lint-go lint-web

test: web
	go test -v -race ./...

build-lambda:
	mkdir -p build
	GOOS=linux GOARCH=$(LAMBDA_ARCH) CGO_ENABLED=0 go build -tags lambda.norpc -o build/bootstrap .
	cd build && zip -q function.zip bootstrap

swagger:
	swag init -g internal/api/handler.go -o docs --outputTypes yaml --parseInternal

dev:
	./scripts/dev.sh

dev-db:
	docker run --rm -p 8000:8000 amazon/dynamodb-local -jar DynamoDBLocal.jar -inMemory -sharedDb

dev-api:
	go run ./cmd/local

dev-web:
	cd web && npm run dev

tf-init:
	cd terraform && terraform init

tf-plan: build-lambda
	cd terraform && terraform plan

tf-apply: build-lambda
	cd terraform && terraform apply

tf-destroy:
	cd terraform && terraform destroy

clean:
	rm -rf build data web/dist
