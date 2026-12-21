FROM node:22-bookworm-slim AS node
FROM boxer-local/kong-oss:3.9.1-0.6.0
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY manager/ /opt/manager/
COPY gui/ /usr/local/kong/gui/
COPY worker.lua /opt/kong/plugins/boxer/worker.lua
COPY --chmod=755 check-jq /opt/check-jq
RUN printf '.' | /opt/check-jq && node --version
