module github.com/antti/home-warehouse/go-backend

// Patch-pinned ON PURPOSE — this is a security floor, not a stray `go get`.
// Go 1.25 stopped receiving stdlib security fixes when 1.27 shipped; the floor
// now tracks the newest 1.27 patch (moved 2026-12-20 with the deps refresh).
// osv/govulncheck report stdlib advisories as "Fixed in go1.27.x". Relaxing it to `go 1.27.0` makes
// govulncheck report reachable stdlib vulnerabilities on any machine whose
// local toolchain is older, which is exactly what happened when it was tried.
// Tools that cannot honour it (osv-scanner ships Go 1.25.3 with
// GOTOOLCHAIN=local) must be configured around it — see
// .github/workflows/security-backend.yml — never by lowering this line.
go 1.27.5

require (
	github.com/SherClockHolmes/webpush-go v1.4.0
	github.com/brianvoe/gofakeit/v7 v7.19.1
	github.com/corona10/goimagehash v1.1.0
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/disintegration/imaging v1.6.2
	github.com/go-chi/chi/v5 v5.5.0
	github.com/golang-jwt/jwt/v5 v5.4.0
	github.com/google/uuid v1.6.0
	github.com/hibiken/asynq v0.26.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/joho/godotenv v1.5.1
	github.com/kolesa-team/go-webp v1.0.6
	github.com/modelcontextprotocol/go-sdk v1.9.1
	github.com/mssola/useragent v1.0.0
	github.com/redis/go-redis/v9 v9.24.1
	github.com/stretchr/testify v1.12.1
	github.com/xuri/excelize/v2 v2.11.1
	golang.org/x/crypto v0.62.0
	golang.org/x/image v0.49.0
	golang.org/x/oauth2 v0.38.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/google/jsonschema-go v0.4.4 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/nfnt/resize v0.0.0-20180221191011-83c6a9932646 // indirect
	github.com/richardlehane/mscfb v1.0.10 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/rogpeppe/go-internal v1.14.1 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/stretchr/objx v0.5.3 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/xuri/efp v0.0.3-0.20260924042702-217b81952dec // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.uber.org/atomic v1.12.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)
