# syntax=docker/dockerfile:1

# --- 1. icon collection (pinned in scripts/fetch-icons.sh) ------------------
# Both build stages run on the build machine, so multi-arch builds need no
# emulation: the icons are plain SVGs and Go cross-compiles natively. The
# final stage has no RUN step for the same reason.
FROM --platform=$BUILDPLATFORM alpine:3 AS icons
RUN apk add --no-cache git
COPY scripts/fetch-icons.sh /fetch-icons.sh
RUN sh /fetch-icons.sh /icons

# --- 2. static Go binary ----------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /homepage .
# distroless has no shell, so prepare the data directory here
RUN mkdir /data

# --- 3. final image ---------------------------------------------------------
# No shell, no package manager: just the binary and the icons. The
# healthcheck is a subcommand of the binary for the same reason.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /homepage /homepage
COPY --from=icons /icons /icons
COPY --from=build --chown=nonroot:nonroot /data /data

ENV ADDR=:8080 DATA_DIR=/data ICONS_DIR=/icons
EXPOSE 8080
VOLUME /data
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s \
    CMD ["/homepage", "healthcheck"]
ENTRYPOINT ["/homepage"]
