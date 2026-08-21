FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server

FROM alpine:3.20
RUN adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /out/server /app/server
COPY migrations /app/migrations
# Каталог создаём в образе и отдаём приложению: том, подключённый на пустое
# место, достался бы root, и сервер не смог бы в него писать.
RUN mkdir -p /app/data/files && chown -R app:app /app/data
USER app
EXPOSE 8080
ENTRYPOINT ["/app/server"]
