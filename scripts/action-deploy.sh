#!/usr/bin/env bash
# The deploy step of action.yml, which passes its inputs as variables.
set -euo pipefail

# The kubeconfig only exists during the deploy
if [ -n "${KUBECONFIG_CONTENT:-}" ]; then
  KUBECONFIG="$(mktemp "${RUNNER_TEMP:-/tmp}/kubeconfig.XXXXXX")"
  export KUBECONFIG
  trap 'rm -f "$KUBECONFIG"' EXIT
  printf '%s\n' "$KUBECONFIG_CONTENT" >"$KUBECONFIG"
fi

if [ -n "${REGISTRY:-}${REGISTRY_USERNAME:-}${REGISTRY_PASSWORD:-}" ]; then
  if [ -z "${REGISTRY:-}" ] || [ -z "${REGISTRY_USERNAME:-}" ] || [ -z "${REGISTRY_PASSWORD:-}" ]; then
    echo "::error::registry, registry-username and registry-password go together"
    exit 2
  fi
  printf '%s' "$REGISTRY_PASSWORD" | shipyard registry add "$REGISTRY" "$REGISTRY_USERNAME" --password-stdin
fi
unset KUBECONFIG_CONTENT REGISTRY_PASSWORD

arguments=(deploy --yes --file "${CONFIG_FILE:-paas.yaml}")
[ -z "${IMAGE:-}" ] || arguments+=(--image "$IMAGE")
[ "${DRY_RUN:-false}" != true ] || arguments+=(--dry-run)
shipyard "${arguments[@]}"
