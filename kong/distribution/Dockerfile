ARG KONG_IMAGE=kong:3.9.1
FROM ${KONG_IMAGE}

ARG TARGETARCH
ARG BOXER_VERSION=0.6.0
ARG WORKER_VERSION=0.1.0-dev
ARG BOXER_PLUGINS=bundled,boxer
ARG BOXER_EXTRA_LUA_PATH=";"

USER root
COPY --chown=0:0 plugin/ /opt/boxer/plugins/${BOXER_VERSION}/
COPY --chown=0:0 workers/${TARGETARCH}/ /opt/boxer/workers/${WORKER_VERSION}/
COPY --chown=0:0 assembly.json /opt/boxer/assembly.json

ENV KONG_PLUGINS="${BOXER_PLUGINS}" \
    KONG_LUA_PACKAGE_PATH="/opt/boxer/plugins/${BOXER_VERSION}/?.lua;${BOXER_EXTRA_LUA_PATH}" \
    BOXER_JQ_WORKER="/opt/boxer/workers/${WORKER_VERSION}/boxer-jq-worker" \
    KONG_NGINX_MAIN_ENV="BOXER_JQ_WORKER; env BOXER_AGGREGATE_SERVICES" \
    KONG_ADMIN_LISTEN="127.0.0.1:8001" \
    KONG_ADMIN_GUI_LISTEN="off"

USER kong

COPY --chown=0:0 entrypoint.sh site.lua /opt/boxer/
ENTRYPOINT ["/bin/sh", "/opt/boxer/entrypoint.sh"]
CMD ["kong", "docker-start"]
