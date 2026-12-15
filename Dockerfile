# Canonical Go Dockerfile — see ~/Documents/workspaces/coding/docs/go-dockerfile-guide.md
ARG DOCKER_REGISTRY=docker.io
# The React frontend is built here and copied into the Go build tree before
# `go build`, so the embedded frontend/dist carries the real build rather
# than the .gitkeep placeholder (which serves 503 on /slots).
FROM ${DOCKER_REGISTRY}/node:22-alpine AS frontend
COPY frontend /frontend
WORKDIR /frontend
RUN npm ci && npm run build

FROM ${DOCKER_REGISTRY}/golang:1.27.5 AS build
ARG BUILD_GIT_VERSION=dev
ARG BUILD_GIT_COMMIT=none
ARG BUILD_DATE=unknown
COPY . /workspace
COPY --from=frontend /frontend/dist /workspace/frontend/dist
WORKDIR /workspace
RUN if [ ! -d vendor ]; then go mod download; fi
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -X github.com/bborbe/claude-code-router/pkg.version=${BUILD_GIT_VERSION}" -a -installsuffix cgo -o /main

FROM ${DOCKER_REGISTRY}/alpine:3.24 AS alpine
RUN apk --no-cache add ca-certificates

FROM scratch
ARG BUILD_GIT_VERSION=dev
ARG BUILD_GIT_COMMIT=none
ARG BUILD_DATE=unknown
COPY --from=build /main /main
COPY --from=alpine /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/local/go/lib/time/zoneinfo.zip /
ENV ZONEINFO=/zoneinfo.zip
ENV BUILD_GIT_VERSION=${BUILD_GIT_VERSION}
ENV BUILD_GIT_COMMIT=${BUILD_GIT_COMMIT}
ENV BUILD_DATE=${BUILD_DATE}
ENTRYPOINT ["/main"]
