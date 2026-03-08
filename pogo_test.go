package pogo_test

//go:generate go tool migrate reset --db $TEST_POSTGRES_URL
//go:generate go run ./cmd/pogo generate go $TEST_POSTGRES_URL --outdir ./testdata/postgres
