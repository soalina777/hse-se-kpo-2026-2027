FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/analysis/ ./cmd/analysis/
RUN CGO_ENABLED=0 go build -o /service ./cmd/analysis

FROM scratch
WORKDIR /app
COPY --from=build /service /service
ENTRYPOINT ["/service"]
