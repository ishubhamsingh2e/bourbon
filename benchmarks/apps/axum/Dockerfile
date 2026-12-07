FROM rust:1-bookworm AS builder
WORKDIR /app
COPY Cargo.toml .
COPY src ./src
RUN cargo build --release

FROM debian:bookworm-slim
COPY --from=builder /app/target/release/axum-bench /server
EXPOSE 8080
ENTRYPOINT ["/server"]
