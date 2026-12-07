FROM golang:1.25-alpine AS builder
WORKDIR /app
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -o /out/server .

FROM alpine:3.20
COPY --from=builder /out/server /server
EXPOSE 8080
ENTRYPOINT ["/server"]
