FROM golang:1.27-alpine AS builder
ARG VERSION
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT=""
ARG TARGETPLATFORM
ENV CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH} \
    GOARM=${TARGETVARIANT}
RUN apk add --no-cache build-base
WORKDIR /app
COPY . .
RUN go test ./...
RUN go build -trimpath -ldflags "-s -w" -o smart-history ./cmd/smart-history
RUN go build -a -ldflags "-s -w" -trimpath -o smarttest .

FROM alpine:latest
RUN apk add --no-cache smartmontools
COPY --from=builder /app/smarttest /usr/local/bin/smarttest
COPY --from=builder /app/smart-history /usr/local/bin/smart-history
ENTRYPOINT ["/usr/local/bin/smarttest"]
