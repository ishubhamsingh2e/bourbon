FROM golang:1.26-alpine AS builder
WORKDIR /repo
COPY framework ./framework
COPY adapters/fasthttp ./adapters/fasthttp
COPY benchmarks/apps/bourbon-fasthttp ./benchmarks/apps/bourbon-fasthttp
WORKDIR /repo/benchmarks/apps/bourbon-fasthttp
RUN GOWORK=off go mod tidy && CGO_ENABLED=0 GOWORK=off go build -o /out/server .

FROM alpine:3.20
COPY --from=builder /out/server /server
EXPOSE 8080
ENTRYPOINT ["/server"]
