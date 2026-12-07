FROM golang:latest AS builder
ENV GOTOOLCHAIN=auto
RUN apt-get update && apt-get install -y --no-install-recommends git && rm -rf /var/lib/apt/lists/*
WORKDIR /app
RUN git clone --depth=1 https://github.com/laravel/go.git .
COPY routes/api.go ./routes/api.go
COPY bootstrap/app.go ./bootstrap/app.go
RUN CGO_ENABLED=0 go build -o /out/server .

FROM alpine:3.20
WORKDIR /app
ENV APP_ENV=production
ENV APP_URL=http://127.0.0.1:18080
COPY --from=builder /out/server /server
EXPOSE 8080
ENTRYPOINT ["/server", "serve", "--host", "0.0.0.0", "--port", "8080"]
