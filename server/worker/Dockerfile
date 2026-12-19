# syntax=docker/dockerfile:1

# --- Build -----------------------------------------------------------------
FROM golang:1.26.12 AS build

WORKDIR /src

# Populate the module cache first so source-only changes reuse the layer.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrations

# Upload staging uses os.CreateTemp (TMPDIR). Make sure a world-writable /tmp
# exists in the runtime image, since the distroless static image starts as
# nonroot and must not depend on the host.
RUN mkdir -p /out/tmp && chmod 1777 /out/tmp

# --- Runtime ---------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

ENV TMPDIR=/tmp

COPY --from=build /out/worker /worker
COPY --from=build /out/migrate /migrate
COPY --from=build /out/tmp /tmp

USER nonroot:nonroot

EXPOSE 8000

ENTRYPOINT ["/worker"]
