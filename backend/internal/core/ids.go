package core

import (
	"crypto/rand"
	"encoding/base64"
)

func newID(prefix string) string {
	return prefix + randomToken()
}

func randomToken() string {
	data := make([]byte, 18)
	if _, err := rand.Read(data); err != nil {
		panic("kelivela: entropy source failed")
	}
	return base64.RawURLEncoding.EncodeToString(data)
}
