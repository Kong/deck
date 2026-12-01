#!/bin/bash
# Generates an ML-DSA CA + localhost server cert for the Kong Admin API TLS
# listener. Runs openssl inside alpine (>= 3.22 ships OpenSSL 3.5+ with ML-DSA),
# because ubuntu-latest's OpenSSL 3.0 can't generate ML-DSA keys.
#
# Usage: gen_mldsa_certs.sh <out-dir> [mldsa44|mldsa65|mldsa87]
set -euo pipefail

OUT_DIR=$(mkdir -p "${1:?usage: $0 <out-dir> [alg]}" && cd "$1" && pwd)
ALG=${2:-mldsa65}
ALG_NAME=$(echo "${ALG}" | sed -E 's/^mldsa/ML-DSA-/')

docker run --rm -v "${OUT_DIR}:/out" -e "ALG_NAME=${ALG_NAME}" alpine:3.22 sh -euc '
  apk add --no-cache openssl >/dev/null
  cd /out
  cat > server.ext <<EXT
subjectAltName=DNS:localhost,IP:127.0.0.1
extendedKeyUsage=serverAuth
keyUsage=digitalSignature
basicConstraints=CA:FALSE
EXT
  openssl req -x509 -newkey "$ALG_NAME" -nodes -days 2 -subj "/CN=deck-ci-test-ca" \
    -keyout ca.key -out ca.pem
  openssl req -newkey "$ALG_NAME" -nodes -subj "/CN=localhost" \
    -keyout server.key -out server.csr
  openssl x509 -req -in server.csr -days 2 \
    -CA ca.pem -CAkey ca.key -CAcreateserial -extfile server.ext -out server.crt
  openssl verify -CAfile ca.pem server.crt
  chmod 644 server.key   # test-only: lets the container user read it
'
