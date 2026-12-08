FROM golang:1.26.11-trixie AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/insurance-quote-api ./cmd/api

FROM gcr.io/distroless/static-debian13:nonroot

WORKDIR /app

COPY --from=build /out/insurance-quote-api ./insurance-quote-api
COPY api ./api

USER nonroot:nonroot

EXPOSE 8080

ENTRYPOINT ["/app/insurance-quote-api"]
