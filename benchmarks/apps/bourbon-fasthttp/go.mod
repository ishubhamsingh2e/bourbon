module bourbon-fasthttp-bench

go 1.26.0

require (
	github.com/ishubhamsingh2e/bourbon/adapters/fasthttp v0.0.1
	github.com/ishubhamsingh2e/bourbon/framework v0.0.1
)

require (
	github.com/georgysavva/scany/v2 v2.1.4 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/molecule-man/go-brrr v1.3.1 // indirect
	github.com/valyala/bytebufferpool v1.0.0 // indirect
	github.com/valyala/fasthttp v1.81.0 // indirect
)

replace (
	github.com/ishubhamsingh2e/bourbon/adapters/fasthttp => ../../../adapters/fasthttp
	github.com/ishubhamsingh2e/bourbon/framework => ../../../framework
)
