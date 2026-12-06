FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/gateway/ ./cmd/gateway/
RUN CGO_ENABLED=0 go build -o /service ./cmd/gateway

FROM scratch
WORKDIR /app
COPY --from=build /service /service
ENTRYPOINT ["/service"]
