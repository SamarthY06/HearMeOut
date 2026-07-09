# Build from the repo root context (single Go module).
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./services/server/cmd/server
RUN CGO_ENABLED=0 go build -o /out/seed ./services/server/cmd/seed
RUN CGO_ENABLED=0 go build -o /out/migrate ./services/server/cmd/migrate
RUN CGO_ENABLED=0 go build -o /out/notifier ./services/server/cmd/notifier

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /app/server
COPY --from=build /out/seed /app/seed
COPY --from=build /out/migrate /app/migrate
COPY --from=build /out/notifier /app/notifier
# Migrations ship in the image so `migrate` can run as a one-shot in prod.
COPY --from=build /src/db/migrations /app/db/migrations
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
