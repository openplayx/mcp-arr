FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/mcp-arr ./src/cmd/mcp-arr

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tini && adduser -D -H -u 10001 app
COPY --from=build /out/mcp-arr /usr/local/bin/mcp-arr
USER app
ENV LISTEN=:8830
EXPOSE 8830
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8830/healthz >/dev/null || exit 1
ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/mcp-arr"]
