BINARY_NAME=app
TAG=$(shell git describe --tags --exact-match 2>/dev/null)
DOCKER_REGISTRY=mxssl

.PHONY: all build clean lint test tidy deps-update modernize github-release-dry github-release docker-release

all: build

build:
	CGO_ENABLED=0 go build -trimpath -o ${BINARY_NAME} .

clean:
	rm -f ${BINARY_NAME}
	rm -rf dist

lint:
	golangci-lint run -v

test:
	go test -race -v ./...

tidy:
	go mod tidy

deps-update:
	go get -u -t ./...
	go mod tidy

modernize:
	go fix ./...

github-release-dry:
	goreleaser release --clean --snapshot --skip=publish

github-release:
	@echo "TAG: ${TAG}"
	goreleaser release --clean

docker-release:
	@test -n "${TAG}" || (echo "HEAD is not tagged" && exit 1)
	@echo "Registry: ${DOCKER_REGISTRY}"
	@echo "TAG: ${TAG}"
	docker build --tag ${DOCKER_REGISTRY}/selectel-billing-exporter:${TAG} .
	docker push ${DOCKER_REGISTRY}/selectel-billing-exporter:${TAG}
