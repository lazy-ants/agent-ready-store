FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/agentready ./cmd/agentready

# The static distroless image ships CA certificates, which HTTPS audits need.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/agentready /agentready
ENTRYPOINT ["/agentready"]
