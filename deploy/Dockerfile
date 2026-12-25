# The SPA is built once on the build platform; the hub embeds web/build (web/embed.go).
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim@sha256:be979e5523c76fa4d5ca4ebd3099078f220aa47ec39c48ad5b5df9314debd6eb AS web
WORKDIR /web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/.npmrc ./
RUN corepack enable && pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/
COPY --from=web /web/build/ ./web/build/
# The compile cache outlives a changed source layer, so a rebuild compiles only the changed packages.
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X github.com/watchet-dev/watchet/internal/version.Version=$VERSION -X github.com/watchet-dev/watchet/internal/version.Commit=$COMMIT -X github.com/watchet-dev/watchet/internal/version.Date=$DATE" \
    -o /out/watchet ./cmd/hub

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/watchet /watchet
USER 65532:65532
WORKDIR /data
ENV WATCHET_HTTP=0.0.0.0:8090 WATCHET_DATA_DIR=/data
VOLUME /data
EXPOSE 8090
# The start period covers the migration of a large database, which runs before the port opens.
HEALTHCHECK --start-period=5m --interval=10s --timeout=4s CMD ["/watchet", "healthcheck"]
ENTRYPOINT ["/watchet"]
CMD ["serve"]
