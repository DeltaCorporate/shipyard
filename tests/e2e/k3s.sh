#!/usr/bin/env bash
# Run a throwaway k3s cluster in Docker for the end-to-end tests.
#
#   k3s.sh up     start it and print the E2E_* variables
#   k3s.sh env    print the variables of the running cluster
#
# The cluster is the Docker container "shipyard-e2e". Remove that container when
# you are done with it. This script never reads or writes ~/.kube/config.
set -euo pipefail

NAME="${E2E_CLUSTER_NAME:-shipyard-e2e}"
IMAGE="${E2E_K3S_IMAGE:-rancher/k3s:v1.33.5-k3s1}"
TMP="${TMPDIR:-/tmp}"
KUBECONFIG_FILE="${TMP%/}/$NAME.kubeconfig"

port() { docker port "$NAME" "$1/tcp" | head -n1 | sed 's/.*://'; }
kc() { docker exec "$NAME" kubectl "$@"; }

wait_for() {
  local what="$1"
  shift
  for _ in $(seq 1 90); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 2
  done
  echo "timed out waiting for $what" >&2
  docker logs --tail 40 "$NAME" >&2
  return 1
}

print_env() {
  (
    umask 077
    docker exec "$NAME" cat /etc/rancher/k3s/k3s.yaml |
      sed "s#https://127.0.0.1:6443#https://127.0.0.1:$(port 6443)#" >"$KUBECONFIG_FILE.$$"
  )
  # Replace it in one step: another run may be reading it.
  mv "$KUBECONFIG_FILE.$$" "$KUBECONFIG_FILE"
  echo "export E2E_KUBECONFIG=$KUBECONFIG_FILE"
  echo "export E2E_HTTPS_PORT=$(port 443)"
  echo "export E2E_HTTP_PORT=$(port 80)"
}

case "${1:-}" in
  up)
    # Fails if the container already exists: use "env" then.
    docker run -d --name "$NAME" --privileged --tmpfs /run --tmpfs /var/run \
      -p 127.0.0.1::6443 -p 127.0.0.1::443 -p 127.0.0.1::80 \
      "$IMAGE" server --tls-san 127.0.0.1 >&2
    wait_for "the Kubernetes API" kc get --raw /readyz
    wait_for "Traefik" kc -n kube-system rollout status deploy/traefik --timeout=2s
    print_env
    ;;
  env)
    print_env
    ;;
  *)
    echo "usage: $0 up|env" >&2
    exit 2
    ;;
esac
