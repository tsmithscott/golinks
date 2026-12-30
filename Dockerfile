# The digests pin exact images. Dependabot updates them.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY . .
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/golinks . \
 && mkdir /out/search.db

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.source=https://github.com/tsmithscott/golinks \
      org.opencontainers.image.licenses=MIT
COPY --from=build /out/golinks /golinks
COPY LICENSE NOTICE /
# A new volume mounted here takes its owner from this directory.
COPY --from=build --chown=65532:65532 /out/search.db /search.db
ENV DBPATH=/search.db
USER 65532:65532
EXPOSE 8000
ENTRYPOINT ["/golinks"]
