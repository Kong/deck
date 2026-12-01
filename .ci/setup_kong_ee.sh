#!/bin/bash

set -euo pipefail

source ./.ci/lib.sh

MY_SECRET_CERT='''-----BEGIN CERTIFICATE-----
MIIEczCCAlugAwIBAgIJAMw8/GAiHIFBMA0GCSqGSIb3DQEBCwUAMDYxCzAJBgNV
BAYTAlVTMRMwEQYDVQQIDApDYWxpZm9ybmlhMRIwEAYDVQQDDAlsb2NhbGhvc3Qw
HhcNMjIxMDA0MTg1MjI5WhcNMjcxMDAzMTg1MjI5WjA2MQswCQYDVQQGEwJVUzET
MBEGA1UECAwKQ2FsaWZvcm5pYTESMBAGA1UEAwwJbG9jYWxob3N0MIIBIjANBgkq
hkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA3LUv6RauFfFn4a2BNSTE5oQNhASBh2Lk
0Gd0tfPcmTzJbohFwyAGskYj0NBRxnRVZdLPeoZIQyYSaiPWyeDITnXyKk3Nh9Zk
xQ03YsbZCk9jIsp78/ECdnYCCS4dpYGswu8b37dxUta+6AhEEte73ezrAhc+ZIy5
2yjcix4P5+vfhBf0EzBT8D7z+wZjji3F/A969EqphFwPz3KudkTOR6d0bQEVbN3x
cg4lcj49RzwS4sPbq6ub52QrKcx8s+d9bqC/nhHLn1HM/eef+cxROedcIWZs5RvG
mk/H+K2lcKL33gIcXgzSeunobV+8xwwoYk4GZroXjavUkgelKKjQBQIDAQABo4GD
MIGAMFAGA1UdIwRJMEehOqQ4MDYxCzAJBgNVBAYTAlVTMRMwEQYDVQQIDApDYWxp
Zm9ybmlhMRIwEAYDVQQDDAlsb2NhbGhvc3SCCQCjgi452nKnUDAJBgNVHRMEAjAA
MAsGA1UdDwQEAwIE8DAUBgNVHREEDTALgglsb2NhbGhvc3QwDQYJKoZIhvcNAQEL
BQADggIBAJiKfxuh2g0fYcR7s6iiiOMhT1ZZoXhyDhoHUUMlyN9Lm549PBQHOX6V
f/g+jqVawIrGLaQbTbPoq0XPTZohk4aYwSgU2Th3Ku8Q73FfO0MM1jjop3WCatNF
VZj/GBc9uVunOV5aMcMIs2dFU2fwH4ZjOwnv7rJRldoW1Qlk3uWeIktbmv4yZKvu
FWPuo3ks+7B+BniqKXuYkNcuhlE+iVr3kJ55qRgX1RxKo4CB3Tynkp7sikp4al7x
jlHSM9YAqvPFFMOhlU2U3SxE4CLasL99zP0ChINKp9XqzW/qo+F0/Jd4rZmddU2f
M9Cx62cc0L5IlsHLVJj3zwHZzc/ifpBUeebB98IjoQAfiRkbX0Oe/c2TxtR4o/RH
GWNeKCThdliZkXaLiOPswOV1BYfA00etorcY0CIy0aTaZgfvrYsJe4aT/hkF/JvF
tHJ/iD67m8RhLysRL/w50+quVMluUDqJps0HhKrB9wzNJWrddWhvplVeuOXEJfTM
i80W1JE4OApdISMEn56vRi+BMQMgIeYWznfyQnI4G3rUJQFMI5KzLxkvfYNTF3Ci
3Am0KaJ7X2oLOq4Qc6CM3qDkvvId61COlfJb2Fo3ETnoT66mxcb6bjtz1WTWOopm
UcmBKErRUKksINUxwuvP/VW007tXOjZH7wmiM2IW5LUZVkbhB1iE
-----END CERTIFICATE-----'''

MY_SECRET_KEY='''-----BEGIN RSA PRIVATE KEY-----
MIIEpgIBAAKCAQEA3LUv6RauFfFn4a2BNSTE5oQNhASBh2Lk0Gd0tfPcmTzJbohF
wyAGskYj0NBRxnRVZdLPeoZIQyYSaiPWyeDITnXyKk3Nh9ZkxQ03YsbZCk9jIsp7
8/ECdnYCCS4dpYGswu8b37dxUta+6AhEEte73ezrAhc+ZIy52yjcix4P5+vfhBf0
EzBT8D7z+wZjji3F/A969EqphFwPz3KudkTOR6d0bQEVbN3xcg4lcj49RzwS4sPb
q6ub52QrKcx8s+d9bqC/nhHLn1HM/eef+cxROedcIWZs5RvGmk/H+K2lcKL33gIc
XgzSeunobV+8xwwoYk4GZroXjavUkgelKKjQBQIDAQABAoIBAQDcd/nmAwvfS4iT
vTgGmDZAdsTxjXa+gSFEtTO21mUUhc5JpcLaSdGmn74DRzWI4oiz8EPlhuIEgbF/
aVGT1AEDr3o6nAGloZqD5NHgz/XbALZs+IudgLEPGI6sEO74d3LWPvg/IAYJ1A5b
xnYJxIscAyA2tHVVB+ZYcJbuORd2eSKeZSjfEfX8/DN8sKD+4DK9g/GiVlOJBG/d
bSoZmcRv3HXpnSKTvCydkxbBliD/8H7jRvkCOi2VcYT9+08rucwXc6v+q9wiQ/b7
hPdBn6KqDKRO9HPZYVkztlsdHXnthq16QyNPOk2umggfyXMIPhYBcW/dZ5xNqxBD
KiInqjbBAoGBAP3s/FS8GvFJ80pwtA0AUtB7Lo3ZASSs9dq+Dr8binPpp/1qz3hJ
Q/gRC9EP63MOWA2PK22D4qsjTfrBpqxLaalZCbCJGDGT+2knTN+qsOJ3//qI5zjj
cFEcnWcJ3bI5eLAU/2GKViyXzdGlZxBbc4zKBUSyxMAUewr3PsqEO0SJAoGBAN6C
vEYAbNuCZagtDrhhGYb+8rbSKZA7K4QjJcLTyZZ+z4ohWRW9tVyEXkszIwCRrs3y
rhHJU+z1bJOXxIin1i5tCzVlG6iNLct9dm2Z5v4hbDGNw4HhIV0l+tXrVGhkM/1v
vbRhldQA0H9iwWx+bKNS3lVLeUvYu4udmzrY74idAoGBAJ/8zQ9mZWNZwJxKXmdC
qOsKcc6Vx46gG1dzID9wzs8xjNKylX2oS9bkhpl2elbH1trUNfyOeCZz3BH+KVGt
QimdG+nKtx+lqWYbiOfz1/cYvIPR9j11r7KrYNEm+jPs2gm3cSC31IvMKbXJjSJV
PHycXK1oJWcQgGXsWfenUOBhAoGBAKezvRa9Z04h/2A7ZWbNuCGosWHdD/pmvit/
Ggy29q54sQ8Yhz39l109Xpwq1GyvYCJUj6FULe7gIo8yyat9Y83l3ZbGt4vXq/Y8
fy+n2RMcOaE3iWywMyczYtQr45gyPYT73OzAx93bJ0l7MvEEb/jAklWS5r6lgOR/
SumVayN5AoGBALLaG16NDrV2L3u/xzxw7uy5b3prpEi4wgZd4i72XaK+dMqtNVYy
KlBs7O9y+fc4AIIn6JD+9tymB1TWEn1B+3Vv6jmtzbztuCQTbJ6rTT3CFcE6TdyJ
8rYuG3/p2VkcG29TWbQARtj5ewv9p5QNfaecUzN+tps89YzawWQBanwI
-----END RSA PRIVATE KEY-----'''

readonly KONG_IMAGE=${KONG_IMAGE:-kong/kong-gateway}
readonly GATEWAY_CONTAINER_NAME=kong

KONG_ROUTER_FLAVOR=${KONG_ROUTER_FLAVOR:-'traditional_compatible'}
KONG_CUSTOM_PLUGIN_STREAMING_ENABLED=${KONG_CUSTOM_PLUGIN_STREAMING_ENABLED:-'on'}
KONG_ENFORCE_RBAC=${KONG_ENFORCE_RBAC:-'off'}
if [[ "${KONG_ENFORCE_RBAC}" == "on" ]]; then
    KONG_PASSWORD=${KONG_PASSWORD:-'kong_admin_token'}
fi
KONG_PASSWORD=${KONG_PASSWORD:-''}

# Optional: serve the Admin API over TLS (8444) with the cert in this directory
# (needs server.crt / server.key, e.g. from .ci/gen_mldsa_certs.sh).
KONG_ADMIN_TLS_CERT_DIR=${KONG_ADMIN_TLS_CERT_DIR:-}
TLS_ARGS=()
if [[ -n "${KONG_ADMIN_TLS_CERT_DIR}" ]]; then
    TLS_ARGS=(
        -v "$(cd "${KONG_ADMIN_TLS_CERT_DIR}" && pwd):/certs:ro"
        -e "KONG_ADMIN_SSL_CERT=/certs/server.crt"
        -e "KONG_ADMIN_SSL_CERT_KEY=/certs/server.key"
    )
    ADMIN_LISTEN="0.0.0.0:8001, 0.0.0.0:8444 ssl"
else
    ADMIN_LISTEN="0.0.0.0:8001"
fi

initNetwork
initDb
initMigrations "${KONG_IMAGE}" \
    -e "KONG_LICENSE_DATA=${KONG_LICENSE_DATA}" \
    -e "KONG_PASSWORD=${KONG_PASSWORD}"

# Start Kong Gateway EE
docker run \
    --detach \
    --name $GATEWAY_CONTAINER_NAME \
    "${DOCKER_ARGS[@]}" \
    -e "KONG_ADMIN_LISTEN=${ADMIN_LISTEN}" \
    ${TLS_ARGS[@]+"${TLS_ARGS[@]}"} \
    -e "KONG_PORTAL_GUI_URI=127.0.0.1:8003" \
    -e "KONG_ADMIN_GUI_URL=http://127.0.0.1:8002" \
    -e "KONG_LICENSE_DATA=$KONG_LICENSE_DATA" \
    -e "MY_SECRET_CERT=$MY_SECRET_CERT" \
    -e "MY_SECRET_KEY=$MY_SECRET_KEY" \
    -e "KONG_ROUTER_FLAVOR=${KONG_ROUTER_FLAVOR}" \
    -e "KONG_CUSTOM_PLUGIN_STREAMING_ENABLED=${KONG_CUSTOM_PLUGIN_STREAMING_ENABLED}" \
    -e "KONG_ENFORCE_RBAC=${KONG_ENFORCE_RBAC}" \
    -e "KONG_PASSWORD=${KONG_PASSWORD}" \
    -e KONG_SSL_CIPHER_SUITE="pqc" \
    -e KONG_SSL_PROTOCOLS="TLSv1.3" \
    -e KONG_SSL_REQUIRE_PQC="on" \
    -p 8000:8000 \
    -p 8443:8443 \
    -p 8001:8001 \
    -p 8444:8444 \
    -p 8002:8002 \
    -p 8445:8445 \
    -p 8003:8003 \
    -p 8004:8004 \
    "$KONG_IMAGE"

waitContainer "${GATEWAY_CONTAINER_NAME}" kong health

# `kong health` only reports that nginx is running. With RBAC enforced, the
# Admin API can still answer 401 "Invalid RBAC credentials" to a valid token
# for a short window after startup, which made the first test request flaky.
# Wait (bounded, 10 tries 2s apart) until the seeded admin token is actually accepted.
if [[ "${KONG_ENFORCE_RBAC}" == "on" ]]; then
    rbac_ready=false
    for attempt in {1..10}; do
        status=$(curl -s -o /dev/null -w '%{http_code}' \
            -H "Kong-Admin-Token: ${KONG_PASSWORD}" \
            http://127.0.0.1:8001/ || true)
        if [[ "${status}" == "200" ]]; then
            rbac_ready=true
            break
        fi
        echo "waiting for RBAC admin token to be accepted (attempt ${attempt}/10, last status: ${status:-none})"
        sleep 2
    done
    if [[ "${rbac_ready}" != "true" ]]; then
        echo "FATAL: Admin API did not accept the RBAC admin token within ~20s"
        docker logs --tail 50 "${GATEWAY_CONTAINER_NAME}" || true
        exit 1
    fi
fi
