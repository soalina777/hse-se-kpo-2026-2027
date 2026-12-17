FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG SERVICE
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /service "./cmd/${SERVICE}"

FROM alpine:3.22
COPY --from=build /service /usr/local/bin/service
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/service"]
