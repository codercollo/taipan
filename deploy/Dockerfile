FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG DEVTOOLS=false
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    if [ "$DEVTOOLS" = "true" ]; then go build -tags devtools -o /out/taipan ./cmd/taipan && go build -tags devtools -o /out/taipan-dev ./cmd/taipan-dev; else go build -o /out/taipan ./cmd/taipan; fi

FROM alpine:3.22
RUN apk add --no-cache ca-certificates ffmpeg
WORKDIR /app
COPY --from=build /out/taipan /app/taipan
COPY migrations /app/migrations
ENTRYPOINT ["/app/taipan"]
