FROM golang:1.26.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -o gateway/bin/gateway ./gateway \
    && CGO_ENABLED=0 go build -buildvcs=false -trimpath -o services/demo/bin/demo ./services/demo/cmd

FROM alpine:3.22 AS runtime
WORKDIR /app
USER 65532:65532

FROM runtime AS demo
COPY --from=build /src/services/demo/bin/demo /app/demo
COPY services/demo/resources/config.container.yaml /app/config.yaml
EXPOSE 8810 8811
HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=5 \
    CMD wget -q -O /dev/null http://127.0.0.1:8811/ready
ENTRYPOINT ["/app/demo"]
CMD ["-c", "/app/config.yaml"]

FROM runtime AS gateway
COPY --from=build /src/gateway/bin/gateway /app/gateway
COPY gateway/resources/config.container.yaml /app/config.yaml
EXPOSE 7900
HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=5 \
    CMD wget -q -O /dev/null http://127.0.0.1:7900/api/health
ENTRYPOINT ["/app/gateway"]
CMD ["-c", "/app/config.yaml"]
