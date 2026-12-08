package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTypedRouteConstraintsAndFallthrough(t *testing.T) {
	r := NewHTTP()
	r.Handle("/users/new", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("static:new"))
	})
	r.Handle("/users/{id:int}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("int:" + URLParam(req, "id")))
	})
	r.Handle("/orders/{id:uuid}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("uuid:" + URLParam(req, "id")))
	})
	r.Handle("/posts/{slug:slug}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("slug:" + URLParam(req, "slug")))
	})
	r.Handle("/prices/{amount:float}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("float:" + URLParam(req, "amount")))
	})
	r.Handle("/flags/{active:bool}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("bool:" + URLParam(req, "active")))
	})
	r.Handle("/items/{code:[A-Z]{3}-[0-9]{2}}", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("regex:" + URLParam(req, "code")))
	})

	cases := []struct {
		path string
		code int
		body string
	}{
		{"/users/new", http.StatusOK, "static:new"},
		{"/users/42", http.StatusOK, "int:42"},
		{"/users/-7", http.StatusOK, "int:-7"},
		{"/users/abc", http.StatusNotFound, ""},
		{"/orders/550e8400-e29b-41d4-a716-446655440000", http.StatusOK, "uuid:550e8400-e29b-41d4-a716-446655440000"},
		{"/orders/not-a-uuid", http.StatusNotFound, ""},
		{"/posts/hello-bourbon-2", http.StatusOK, "slug:hello-bourbon-2"},
		{"/posts/Bad_Slug", http.StatusNotFound, ""},
		{"/prices/19.99", http.StatusOK, "float:19.99"},
		{"/prices/free", http.StatusNotFound, ""},
		{"/flags/true", http.StatusOK, "bool:true"},
		{"/flags/maybe", http.StatusNotFound, ""},
		{"/items/SKU-12", http.StatusOK, "regex:SKU-12"},
		{"/items/sku-12", http.StatusNotFound, ""},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Errorf("%s: got status %d, want %d", tc.path, rec.Code, tc.code)
		}
		if tc.body != "" && rec.Body.String() != tc.body {
			t.Errorf("%s: got body %q, want %q", tc.path, rec.Body.String(), tc.body)
		}
	}
}
