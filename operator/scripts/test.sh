#!/bin/bash
# ============================================================
# Run all tests with coverage
# ============================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="${SCRIPT_DIR}/.."

cd "${PROJECT_DIR}"

echo "Running tests..."
go test ./... -coverprofile=coverage.out -v

echo ""
echo "Coverage summary:"
go tool cover -func=coverage.out | tail -1

echo ""
echo "Coverage report saved to coverage.out"
echo "To view HTML report: go tool cover -html=coverage.out"
