# syntax=docker/dockerfile:1.7
FROM oven/bun:1.3.14-alpine AS web-build
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
COPY web/vendor ./vendor
RUN bun install --frozen-lockfile
COPY VERSION CHANGELOG.md README.md /src/
COPY assets /src/assets
COPY web ./
COPY backend/internal/ecommerceagent/platform_knowledge.json /src/backend/internal/ecommerceagent/platform_knowledge.json
ARG REVISION
ARG BUILD_TIME
ENV VITE_APP_BASE_PATH=/studio
ENV CANVAS_BUILD_COMMIT=${REVISION}
ENV CANVAS_BUILD_TIME=${BUILD_TIME}
ENV NODE_OPTIONS=--max-old-space-size=3072
RUN bun --bun ./node_modules/vite/bin/vite.js build
RUN test "${#REVISION}" = 40 && printf '%s\n' "${REVISION}" > /src/REVISION

FROM scratch AS web-release
COPY --from=web-build /src/web/dist /web
COPY --from=web-build /src/REVISION /REVISION

FROM golang:1.26.3-alpine AS binary-build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
# sdkproxy contains the original published zip/mod/info, verified by go.sum.
RUN --mount=from=sdkproxy,target=/sdkproxy,ro \
    GONOPROXY=none GONOSUMDB=github.com/Oceanway-AI/* \
    GOPROXY=file:///sdkproxy,https://proxy.golang.org,direct go mod download
COPY backend ./
COPY VERSION /src/VERSION
ARG REVISION
ARG BUILD_TIME
ENV GOMAXPROCS=2
ENV GOMEMLIMIT=2GiB
RUN test "${#REVISION}" = 40 \
    && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -p 2 -mod=readonly -trimpath \
       -ldflags="-s -w -X yingce/backend/internal/buildinfo.Version=$(cat /src/VERSION) -X yingce/backend/internal/buildinfo.Commit=${REVISION} -X yingce/backend/internal/buildinfo.BuildTime=${BUILD_TIME}" \
       -o /out/studio-server ./cmd/server \
    && printf '%s\n' "${REVISION}" > /out/REVISION

FROM scratch AS binary-release
COPY --from=binary-build /out/ /
