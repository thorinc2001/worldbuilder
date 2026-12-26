# World Builder Remote: runs Minecraft Bedrock servers that World Builder on a PC looks after.
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off go build -trimpath -ldflags "-s -w" -o /worldbuilder .

# Mojang only supports its Linux server on Ubuntu 22.04 or later. It needs libcurl.
FROM ubuntu:24.04
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates libcurl4t64 tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir /data && chown 1000:1000 /data
COPY --from=build /worldbuilder /usr/local/bin/worldbuilder
USER 1000:1000
ENV HOME=/data WB_DATA=/data
VOLUME /data
HEALTHCHECK --interval=30s --timeout=6s --start-period=10s CMD ["worldbuilder", "health"]
ENTRYPOINT ["worldbuilder"]
CMD ["remote"]
