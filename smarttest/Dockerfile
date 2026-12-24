FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder
WORKDIR /app
COPY . .
ENV CGO_ENABLED=0
RUN go test ./...
ARG TARGETOS TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/ . ./cmd/smart-history

FROM alpine:latest
RUN apk add --no-cache smartmontools
COPY --from=builder /out/ /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/smarttest"]
