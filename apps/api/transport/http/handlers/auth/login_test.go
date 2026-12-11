package auth

import "testing"

func TestReturnTarget(t *testing.T) {
	const frontend = "https://ta11y.example.com"
	cases := []struct {
		name      string
		requested string
		want      string
	}{
		{"absent falls back to the frontend", "", frontend},
		{"same origin is kept", "https://ta11y.example.com/connect?client_id=x", "https://ta11y.example.com/connect?client_id=x"},
		{"other host is refused", "https://evil.example.com/connect", frontend},
		{"other scheme is refused", "http://ta11y.example.com/connect", frontend},
		{"credentials are refused", "https://user@ta11y.example.com/connect", frontend},
		{"relative is refused", "/connect", frontend},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := returnTarget(tc.requested, frontend); got != tc.want {
				t.Fatalf("returnTarget(%q) = %q, want %q", tc.requested, got, tc.want)
			}
		})
	}
}
