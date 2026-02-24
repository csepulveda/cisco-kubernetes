#!/bin/bash
# ============================================================
# Build and push operator + CNI plugins images to the local registry
# ============================================================
# Usage: ./scripts/build-push.sh [VERSION]
# Example: ./scripts/build-push.sh v0.8.0
# ============================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="${SCRIPT_DIR}/.."

REGISTRY="192.168.100.254:5000"
IMAGE_NAME="cisco-restconf-operator"
CNI_IMAGE_NAME="cni-plugins"
VERSION="${1:-v0.1.0}"

FULL_IMAGE="${REGISTRY}/${IMAGE_NAME}:${VERSION}"
CNI_IMAGE="${REGISTRY}/${CNI_IMAGE_NAME}:${VERSION}"

cd "${PROJECT_DIR}"

echo "================================================"
echo "  Building ${FULL_IMAGE}"
echo "  Building ${CNI_IMAGE}"
echo "================================================"
echo ""

echo "[1/6] Running tests..."
go test ./... -count=1
echo "  Tests passed"

echo ""
echo "[2/6] Building operator image (linux/amd64)..."
docker build \
  --platform linux/amd64 \
  --tag "${FULL_IMAGE}" \
  --tag "${REGISTRY}/${IMAGE_NAME}:latest" \
  .

echo ""
echo "[3/6] Building CNI plugins image (linux/amd64)..."
docker build \
  --platform linux/amd64 \
  --file Dockerfile.cni-plugins \
  --tag "${CNI_IMAGE}" \
  --tag "${REGISTRY}/${CNI_IMAGE_NAME}:latest" \
  .

echo ""
echo "[4/6] Pushing operator image..."
docker push "${FULL_IMAGE}"
docker push "${REGISTRY}/${IMAGE_NAME}:latest"

echo ""
echo "[5/6] Pushing CNI plugins image..."
docker push "${CNI_IMAGE}"
docker push "${REGISTRY}/${CNI_IMAGE_NAME}:latest"

echo ""
echo "[6/6] Verifying images in registry..."
curl -s "http://${REGISTRY}/v2/${IMAGE_NAME}/tags/list" | python3 -m json.tool 2>/dev/null || \
  echo "  (Could not verify - registry may not be accessible from this host)"
curl -s "http://${REGISTRY}/v2/${CNI_IMAGE_NAME}/tags/list" | python3 -m json.tool 2>/dev/null || \
  echo "  (Could not verify - registry may not be accessible from this host)"

echo ""
echo "================================================"
echo "  Build complete: ${FULL_IMAGE}"
echo "  Build complete: ${CNI_IMAGE}"
echo "================================================"
echo ""
echo "To deploy:"
echo "  helm upgrade cisco-restconf-operator ./charts/cisco-restconf-operator \\"
echo "    --set image.tag=${VERSION} \\"
echo "    --set router.username=admin \\"
echo "    --set router.password='<password>'"
