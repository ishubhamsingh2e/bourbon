package fasthttp_test

import (
	"testing"

	fasthttpadapter "github.com/ishubhamsingh2e/bourbon/adapters/fasthttp"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func TestFastHTTPDriverContractCompliance(t *testing.T) {
	contracts.VerifyHTTPDriverContract(t, fasthttpadapter.Config{})
}
