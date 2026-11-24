ARG ARTIFACT_STAGE=source
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm@sha256:b754301872c53d3dff666ec39e3fae971dc6f5ecd5a9b01fdefabbebb0f59901 AS source
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY Makefile ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY tools/agents.sh ./tools/
COPY web/ ./web/
RUN make agents web VERSION="$VERSION" COMMIT="$COMMIT" DATE="$DATE" && \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -tags agents -trimpath -buildvcs=false \
    -ldflags "-s -w -X github.com/watchet-dev/watchet/internal/version.Version=$VERSION -X github.com/watchet-dev/watchet/internal/version.Commit=$COMMIT -X github.com/watchet-dev/watchet/internal/version.Date=$DATE" \
    -o /out/watchet ./cmd/hub

# GoReleaser supplies the same versioned hub used in the release tarball.
FROM scratch AS release
ARG TARGETPLATFORM
COPY ${TARGETPLATFORM}/watchet /out/watchet

FROM ${ARTIFACT_STAGE} AS artifact

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=artifact /out/watchet /watchet
USER 65532:65532
WORKDIR /data
ENV WATCHET_HTTP=0.0.0.0:8090 WATCHET_DATA_DIR=/data
VOLUME /data
EXPOSE 8090
HEALTHCHECK --interval=10s --timeout=4s CMD ["/watchet", "healthcheck"]
ENTRYPOINT ["/watchet"]
CMD ["serve"]
