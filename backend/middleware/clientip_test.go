package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name    string
		trusted string
		remote  string
		xff     []string
		want    string
	}{
		{"direct client, header ignored", "private", "203.0.113.9:5000", []string{"1.2.3.4"}, "203.0.113.9"},
		{"via caddy on docker network", "private", "172.18.0.3:4000", []string{"198.51.100.7"}, "198.51.100.7"},
		{"client forges leftmost entry", "private", "172.18.0.3:4000", []string{"6.6.6.6, 198.51.100.7"}, "198.51.100.7"},
		{"two trusted hops", "private", "172.18.0.3:4000", []string{"198.51.100.7, 10.0.0.5"}, "198.51.100.7"},
		{"nothing trusted", "", "172.18.0.3:4000", []string{"198.51.100.7"}, "172.18.0.3"},
		{"only specific proxy trusted", "172.18.0.3", "172.18.0.4:4000", []string{"198.51.100.7"}, "172.18.0.4"},
		{"ipv6 peer", "private", "[::1]:4000", []string{"2001:db8::1"}, "2001:db8::1"},
		{"ipv6 direct", "private", "[2001:db8::9]:4000", nil, "2001:db8::9"},
		{"multiple header lines", "private", "10.0.0.2:1", []string{"6.6.6.6", "198.51.100.7"}, "198.51.100.7"},
		{"garbage in chain", "private", "10.0.0.2:1", []string{"not-an-ip"}, "10.0.0.2"},
		{"all hops trusted", "private", "10.0.0.2:1", []string{"10.0.0.9"}, "10.0.0.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ConfigureClientIP("X-Forwarded-For", c.trusted)
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.remote
			for _, v := range c.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := ClientIP(r); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}
