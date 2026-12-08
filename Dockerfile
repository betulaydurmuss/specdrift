FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/specdrift ./cmd/specdrift

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/specdrift /usr/local/bin/specdrift
USER nonroot:nonroot
EXPOSE 8747 8748
ENTRYPOINT ["/usr/local/bin/specdrift"]
CMD ["serve", "-demo", "-addr", "0.0.0.0:8747", "-mock-addr", "0.0.0.0:8748", "-listen-any"]
