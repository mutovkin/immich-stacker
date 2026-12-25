FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG VERSION=dev
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/immich-stacker ./cmd/immich-stacker \
    && mkdir /out/state

# Holds the binary, CA certificates and time zones. There is no shell or package manager.
FROM gcr.io/distroless/static-debian13:latest@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a

LABEL org.opencontainers.image.source="https://github.com/mutovkin/immich-stacker" \
      org.opencontainers.image.description="Stack the files that belong to one shot in Immich" \
      org.opencontainers.image.licenses="MIT"

COPY --from=build /out/immich-stacker /usr/local/bin/immich-stacker

# --apply writes its undo journal under $HOME/.local/state/immich-stack; mount /state to keep it.
COPY --from=build --chown=1000:1000 /out/state /state
# Container logs are JSON. Add "--log-format text" to a command for the readable report.
ENV HOME=/state \
    IMMICH_STACKER_OUTPUT_LOG_FORMAT=json
USER 1000:1000
VOLUME /state

# Only a container with the command "serve" becomes healthy. The others end by themselves.
HEALTHCHECK --interval=1m --timeout=10s --start-period=1m CMD ["/usr/local/bin/immich-stacker", "healthcheck"]

ENTRYPOINT ["/usr/local/bin/immich-stacker"]
