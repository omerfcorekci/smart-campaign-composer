#!/bin/sh
# Runs inside the backend-test container; use `make test-backend`.
set -eu

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
    echo "gofmt needed: $unformatted"
    exit 1
fi

go vet ./...
go test -race -count=1 ./...
