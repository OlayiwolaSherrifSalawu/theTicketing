# Two images from one file:
#   dev   - live reload with air; docker compose uses this (target: dev)
#   final - small production image (the default target), used by Render

FROM golang:1.26.5 AS dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go install github.com/air-verse/air@latest
CMD ["air"]

FROM golang:1.26.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
# Templates are embedded in the binary; migrations and static assets are
# read from disk relative to the working directory.
COPY --from=build /out/server ./server
COPY database ./database
COPY web/static ./web/static
EXPOSE 4000
ENTRYPOINT ["/app/server"]
