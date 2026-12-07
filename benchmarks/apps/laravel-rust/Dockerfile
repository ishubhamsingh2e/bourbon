FROM rust:latest AS builder
RUN apt-get update && apt-get install -y --no-install-recommends git && rm -rf /var/lib/apt/lists/*
WORKDIR /app
RUN git clone --depth=1 https://github.com/laravel/rust.git .
COPY src/routes/api.rs ./src/routes/api.rs
COPY src/app.rs ./src/app.rs
RUN cargo build --release

FROM debian:bookworm-slim
WORKDIR /app
ENV APP_ENV=production
ENV APP_URL=http://127.0.0.1:18080
COPY --from=builder /app/target/release/laravel-rust-skeleton /server
EXPOSE 8080
ENTRYPOINT ["/server", "serve", "--host", "0.0.0.0", "--port", "8080"]
