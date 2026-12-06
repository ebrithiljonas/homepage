# syntax=docker/dockerfile:1

# --- 1. icon collection (pinned in scripts/fetch-icons.sh) ------------------
FROM alpine:3 AS icons
RUN apk add --no-cache git
COPY scripts/fetch-icons.sh /fetch-icons.sh
RUN sh /fetch-icons.sh /icons

# --- 2. static Go binary ----------------------------------------------------
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /homepage .

# --- 3. final image ---------------------------------------------------------
# The binary is static, so it does not depend on the base image. Alpine gives
# a shell for `docker exec` and keeps the image small.
FROM alpine:3
# uid 65532 is what the earlier distroless image used, so existing volumes
# stay writable.
RUN addgroup -g 65532 -S nonroot \
    && adduser -u 65532 -S -G nonroot -H -s /sbin/nologin nonroot \
    && mkdir /data && chown nonroot:nonroot /data
COPY --from=build /homepage /homepage
COPY --from=icons /icons /icons

ENV ADDR=:8080 DATA_DIR=/data ICONS_DIR=/icons
EXPOSE 8080
VOLUME /data
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s \
    CMD ["/homepage", "healthcheck"]
ENTRYPOINT ["/homepage"]
