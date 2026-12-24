# The tq server for Fly.io (docs/shared-inbox.md). Built from the root of the repository.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /tq ./cmd/tq

FROM gcr.io/distroless/static-debian12
COPY --from=build /tq /tq
# Keys come from TQ_SERVE_TOKENS. The proxy of Fly.io stands in front with https.
ENTRYPOINT ["/tq", "serve", "--inbox", "--addr", "0.0.0.0:8080", "--data", "/data"]
