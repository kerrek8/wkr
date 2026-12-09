FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -o /out/bootstrap-admin ./cmd/bootstrap-admin

FROM postgres:16-alpine
COPY --from=build /out/api /api
COPY --from=build /out/bootstrap-admin /bootstrap-admin
RUN mkdir -p /backups && chown postgres:postgres /backups && chmod 700 /backups
EXPOSE 8080
ENTRYPOINT ["/api"]
