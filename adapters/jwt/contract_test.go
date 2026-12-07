package jwt_test

import (
	"testing"

	"github.com/ishubhamsingh2e/bourbon/adapters/jwt"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func TestJWTTokenProviderContractCompliance(t *testing.T) {
	provider := jwt.NewTokenProvider([]byte("jwt_contract_key_1234567890123456"))
	contracts.VerifyAccessTokenIssuerContract(t, provider, provider)
}
