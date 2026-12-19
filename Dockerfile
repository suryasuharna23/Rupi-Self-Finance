# One Dockerfile for every binary in cmd/. Pick one with --build-arg SERVICE=<name>,
# for example: docker build --build-arg SERVICE=parser-service -t rupi/parser-service:dev .
# The default is the single-process monolith used for local runs.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

# Non-root image without a shell (SEC-12)
FROM gcr.io/distroless/static-debian12:nonroot
ARG SERVICE=rupi
COPY --from=build /out/${SERVICE} /app
# Numeric ids: Kubernetes cannot verify that a named user is not root.
USER 65532:65532
EXPOSE 8080 9090
ENTRYPOINT ["/app"]
