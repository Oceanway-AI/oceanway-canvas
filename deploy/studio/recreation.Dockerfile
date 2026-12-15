# Build from a small, explicit input directory, never the Studio working tree.
ARG NODE_IMAGE=node:22.19-alpine
FROM ${NODE_IMAGE} AS distribution
WORKDIR /opt/hypit
ENV PUPPETEER_SKIP_DOWNLOAD=true
COPY hypit.tar /tmp/hypit.tar
RUN tar xf /tmp/hypit.tar -C /opt/hypit && \
    corepack pnpm install --frozen-lockfile --ignore-scripts && \
    test "$(node bin/hypit.mjs --version)" = "0.3.8" && node bin/hypit.mjs --help >/dev/null

FROM ${NODE_IMAGE} AS runtime
RUN apk add --no-cache ca-certificates tzdata wget ffmpeg chromium python3 py3-pillow font-noto-cjk && \
    ln -s /usr/bin/python3 /usr/local/bin/python && \
    addgroup -S app && adduser -S app -G app && \
    mkdir -p /data/recreation && chown -R app:app /data
COPY --from=distribution /opt/hypit /opt/hypit
COPY hypit.zip /opt/hypit-skill.zip
ENV STUDIO_HYPIT_ROOT=/opt/hypit STUDIO_HYPIT_SKILL=/opt/hypit-skill.zip \
    STUDIO_HYPIT_CHROME=/usr/bin/chromium STUDIO_RECREATION_DATA=/data/recreation \
    STUDIO_RECREATION_LIBRARY=/library STUDIO_RECREATION_CATALOG=/library/catalog-offline.json \
    CANVAS_BACKEND_DATA_DIR=/data CANVAS_BACKEND_ADDR=:8080 GIN_MODE=release
WORKDIR /app
COPY recreation/ /app/recreation/
USER app
RUN cd /app/recreation && python -c "import worker, produce, schedule, inspection, edit, project" && ffprobe -version >/dev/null && test -x "$STUDIO_HYPIT_CHROME"

FROM runtime AS studio
COPY --chown=app:app pi/ /app/backend/agent-runtime/pi/
RUN cd /app/backend/agent-runtime/pi && npm ci --omit=dev --ignore-scripts --no-audit --no-fund
COPY --chmod=755 yingce-backend migrate-schema /usr/local/bin/
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=4s --start-period=20s --retries=3 CMD wget -qO- http://127.0.0.1:8080/api/health/ready >/dev/null || exit 1
CMD ["yingce-backend"]
