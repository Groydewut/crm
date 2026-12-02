FROM golang:1.27.4-alpine AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api
RUN mkdir -p /out/media && chmod 0770 /out/media

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /
COPY --from=builder --chown=65532:65532 /out/media /data
ENV MEDIA_DIR=/data
COPY --from=builder /out/api /api
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/api"]
