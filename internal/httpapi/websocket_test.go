package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSameHostOrigin(t *testing.T) {
	tests := []struct {
		origin string
		want   bool
	}{
		{"", true},
		{"https://router.lan:8080", true},
		{"http://router.lan:8080", true},
		{"https://ROUTER.lan:8080", true},
		{"https://evil.example", false},
		{"https://router.lan:9090", false},
		{"://bad-origin", false},
	}
	for _, test := range tests {
		r := httptest.NewRequest("GET", "http://router.lan:8080/ws", nil)
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		if got := sameHostOrigin(r); got != test.want {
			t.Errorf("Origin %q: got %v, want %v", test.origin, got, test.want)
		}
	}
}
