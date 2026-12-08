VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: dev-backend build-frontend test lint-cgo vuln release

dev-backend:
	CGO_ENABLED=0 go run ./cmd/dubdesk --dev-proxy http://localhost:5173

build-frontend:
	cd ../frontend && pnpm install --frozen-lockfile && pnpm run build
	rm -rf cmd/dubdesk/dist && mkdir -p cmd/dubdesk/dist
	touch cmd/dubdesk/dist/.keep
	cp -r ../frontend/dist/. cmd/dubdesk/dist/

test:
	CGO_ENABLED=0 go test -count=1 ./...

lint-cgo:
	@test -z "$$(CGO_ENABLED=0 go list -f '{{if .CgoFiles}}{{.ImportPath}}: {{.CgoFiles}}{{end}}' ./...)"

vuln:
	CGO_ENABLED=0 govulncheck ./...

release: build-frontend
	rm -rf dist && mkdir -p dist
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-linux-amd64 ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-linux-arm64 ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-windows-amd64.exe ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-darwin-arm64 ./cmd/dubdesk
