package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/axisvela/kelivela/backend/internal/model"
)

var errUnauthenticated = errors.New("unauthenticated")

type Authenticator interface {
	Authenticate(*http.Request) (model.Principal, error)
}

type StaticAuth map[string]model.Principal

func (a StaticAuth) Authenticate(r *http.Request) (model.Principal, error) {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return model.Principal{}, errUnauthenticated
	}
	principal, ok := a[strings.TrimPrefix(header, prefix)]
	if !ok || principal.Tenant == "" || principal.Subject == "" {
		return model.Principal{}, errUnauthenticated
	}
	return principal, nil
}
